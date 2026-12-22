#!/usr/bin/env bash
# Sourced only after run.sh verifies the disposable cluster and network policy.

check_manifests() {
    local scenario
    for scenario in baseline candidate-a candidate-b; do
        k -n "$ns" create --dry-run=client -f "deploy/demo/$scenario.yaml" -o json > "$dir/$scenario.json"
    done
    # Reject unrelated changes before deploying either candidate.
    jq -e -s '
        .[0] as $base | .[1] as $a | .[2] as $b |
        ($base.spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem == false)
        and ($a == ($base | .spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem = true))
        and ($b == ($a | .spec.template.spec.containers[0].volumeMounts = [{"name":"tmp","mountPath":"/tmp"}]
                      | .spec.template.spec.volumes = [{"name":"tmp","emptyDir":{"medium":"Memory","sizeLimit":"16Mi"}}]))
    ' "$dir/baseline.json" "$dir/candidate-a.json" "$dir/candidate-b.json" >/dev/null || {
        echo "Unexpected manifest difference" >&2
        return 1
    }
}

# Read the admitted Pod, not just the requested Deployment template.
check_live_pod() {
    jq -e --arg scenario "$1" '
        .spec as $p | $p.containers[0] as $c |
        ($p.containers | length == 1) and ($p.automountServiceAccountToken == false)
        and ($p.securityContext.runAsNonRoot == true) and ($p.securityContext.runAsUser == 65532)
        and ($c.image == "kube-verdict-demo:local") and ($c.imagePullPolicy == "Never")
        and ($c.securityContext.allowPrivilegeEscalation == false)
        and ($c.securityContext.readOnlyRootFilesystem == ($scenario != "baseline"))
        and (if $scenario == "candidate-b" then
                 $p.volumes == [{"name":"tmp","emptyDir":{"medium":"Memory","sizeLimit":"16Mi"}}]
                 and ($c.volumeMounts | length == 1)
                 and ($c.volumeMounts[0] | .name == "tmp" and .mountPath == "/tmp" and (.readOnly != true))
             else
                 ($p.volumes // []) == [] and ($c.volumeMounts // []) == []
             end)
    ' "$2" >/dev/null || { echo "$1: unexpected live Pod configuration" >&2; return 1; }
}

compare_patches() {
    local scenario deadline pod uid image_id baseline_id="" ready restarts exit_code logs checks
    local snapshot="$dir/pod.json"
    check_manifests
    for scenario in baseline candidate-a candidate-b; do
        echo "=== $scenario ==="
        k -n "$ns" create -f "$dir/$scenario.json"
        # Observe the same two outcomes for every case: ready or terminated.
        deadline=$((SECONDS + 60))
        while true; do
            k -n "$ns" get pods -l app=demo -o json --request-timeout=5s |
                jq 'if (.items | length) > 1 then error("multiple demo pods") else .items[0] end' > "$snapshot"
            ready=$(jq -r 'any(.status.conditions[]?; .type == "Ready" and .status == "True")' "$snapshot")
            exit_code=$(jq -r '.status.containerStatuses[0] | .state.terminated.exitCode // .lastState.terminated.exitCode // empty' "$snapshot")
            if [[ "$ready" == true || -n "$exit_code" ]]; then break; fi
            if (( SECONDS >= deadline )); then
                k -n "$ns" get events --sort-by=.metadata.creationTimestamp >&2
                echo "$scenario: timed out before readiness or termination" >&2
                return 1
            fi
            sleep 1
        done
        check_live_pod "$scenario" "$snapshot"
        pod=$(jq -er '.metadata.name' "$snapshot")
        uid=$(jq -er '.metadata.uid' "$snapshot")
        image_id=$(jq -er '.status.containerStatuses[0].imageID | select(length > 0)' "$snapshot")
        if [[ "$scenario" == baseline ]]; then baseline_id=$image_id; fi
        [[ "$image_id" == "$baseline_id" ]] || { echo "Image changed" >&2; return 1; }
        restarts=$(jq -er '.status.containerStatuses[0].restartCount' "$snapshot")
        echo "Pod=$pod imageID=$image_id ready=$ready restarts=$restarts"
        k -n "$ns" get events --field-selector "involvedObject.uid=$uid" -o custom-columns=TYPE:.type,REASON:.reason
        k -n "$ns" get events --field-selector "involvedObject.uid=$uid,type=Warning" \
            -o json | jq -r '.items[] | [.reason, .message] | @tsv'
        if [[ -n "$exit_code" ]]; then
            logs=$(k -n "$ns" logs "$pod" -c demo --previous --tail=5 2>/dev/null ||
                   k -n "$ns" logs "$pod" -c demo --tail=5)
            echo "exit=$exit_code HTTP=NOT_RUN $logs"
            [[ "$scenario" == candidate-a && "$ready" == false && "$exit_code" == 1 &&
               "$logs" == *"Demo startup failed:"*"/tmp/kube-verdict-"*"read-only file system"* ]] || return 1
        else
            [[ "$restarts" == 0 ]] || { echo "$scenario: unexpected restart" >&2; return 1; }
            k -n "$ns" logs "$pod" -c demo --tail=5
            checks=$(k -n "$ns" exec "$pod" -c demo -- /demo-app -check)
            printf '%s\n' "$checks"
            [[ "$scenario" != candidate-a && "$checks" == $'/healthz 200 ok\n/readyz 200 ok\n/smoke 200 ok' ]] || return 1
        fi
        k -n "$ns" delete deployment demo --cascade=foreground --wait --timeout=45s
        k -n "$ns" get pods -l app=demo -o json | jq -e '.items | length == 0' >/dev/null
    done
}
