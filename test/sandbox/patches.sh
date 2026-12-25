#!/usr/bin/env bash
# Sourced only after run.sh verifies the disposable cluster and network policy.

# Allow only the two documented changes relative to the trusted demo.
# Read the same three JSON strings that will be scanned and submitted.
allowed_manifests() {
    jq -e -s '
        .[0] as $base | .[1] as $a | .[2] as $b |
        $base.spec.template.spec as $pod |
        (length == 3) and
        ($pod.containers | length == 1) and
        ($pod.automountServiceAccountToken == false) and
        ($pod.containers[0].securityContext.readOnlyRootFilesystem == false) and
        ($pod.containers[0].securityContext.allowPrivilegeEscalation == false) and
        ($pod.containers[0].securityContext.capabilities.drop == ["ALL"]) and
        (($pod.containers[0].securityContext.privileged // false) == false) and
        (($pod.containers[0].volumeMounts // []) == []) and
        (($pod.volumes // []) == [])
        and ($a == ($base | .spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem = true))
        and ($b == ($a | .spec.template.spec.containers[0].volumeMounts = [{"name":"tmp","mountPath":"/tmp"}]
                      | .spec.template.spec.volumes = [{"name":"tmp","emptyDir":{"medium":"Memory","sizeLimit":"16Mi"}}]))
    ' >/dev/null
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
    local scenario deadline pod uid image_id ready restarts exit_code checks check_status manifest
    local snapshot="$dir/pod.json"
    local check_ok=$'/healthz 200 ok\n/readyz 200 ok\n/smoke 200 ok'
    local -A inputs
    local assessment expected
    for scenario in baseline candidate-a candidate-b; do
        inputs[$scenario]=$(k -n "$ns" create --dry-run=client -f "deploy/demo/$scenario.yaml" -o json)
    done
    readonly -A inputs
    if ! printf '%s\n' "${inputs[baseline]}" "${inputs[candidate-a]}" "${inputs[candidate-b]}" | allowed_manifests; then
        echo "Unexpected manifest difference" >&2
        return 41
    fi
    for scenario in baseline candidate-a candidate-b; do
        echo "=== $scenario ==="
        printf '%s\n' "$scenario" > "$dir/phase"
        # No file is reopened between scanning and creating the Deployment.
        manifest=$(printf '%s' "${inputs[$scenario]}" | sha256sum)
        manifest="sha256:${manifest%% *}"
        expected=pass
        if [[ $scenario == baseline ]]; then expected=fail; fi
        assessment=$(printf '%s' "${inputs[$scenario]}" | .tools/bin/finding -stdin) || return 42
        jq -es --arg digest "$manifest" --arg expected "$expected" '
            length == 1 and .[0].manifest_digest == $digest and .[0].policy_result == $expected
        ' <<< "$assessment" >/dev/null || return 42
        echo "Kyverno $scenario: $expected ($manifest)"
        printf '%s' "${inputs[$scenario]}" | k -n "$ns" create -f -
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
        restarts=$(jq -er '.status.containerStatuses[0].restartCount' "$snapshot")
        echo "Pod=$pod imageID=$image_id ready=$ready restarts=$restarts"
        k -n "$ns" get events --field-selector "involvedObject.uid=$uid" -o custom-columns=TYPE:.type,REASON:.reason
        check_status=null
        checks=""
        : > "$dir/startup.log"
        if [[ -n "$exit_code" ]]; then
            # Match the log to the termination recorded in this snapshot.
            local previous=()
            if ! jq -e '.status.containerStatuses[0].state.terminated' "$snapshot" >/dev/null; then
                previous=(--previous)
            fi
            k -n "$ns" logs "$pod" -c demo "${previous[@]}" --tail=5 --limit-bytes=4096 > "$dir/startup.log"
            echo "exit=$exit_code HTTP=NOT_RUN"
        else
            check_status=0
            checks=$(k -n "$ns" exec "$pod" -c demo -- /demo-app -check 2>&1) || check_status=$?
            if [[ "$check_status" == 0 && "$checks" == "$check_ok" ]]; then
                printf '%s\n' "$checks"
            else
                echo "HTTP check did not complete successfully (status $check_status)" >&2
            fi
            # Reject a restart or replacement between readiness and the smoke check.
            k -n "$ns" get pod "$pod" -o json | jq -e --arg uid "$uid" '
                .metadata.uid == $uid and .status.containerStatuses[0].restartCount == 0
                and any(.status.conditions[]?; .type == "Ready" and .status == "True")
            ' >/dev/null || { echo "$scenario: unstable Pod" >&2; return 1; }
        fi
        jq -c --arg scenario "$scenario" --argjson ready "$ready" --arg manifest "$manifest" --argjson kyverno "$assessment" \
            --argjson exitCode "${exit_code:-null}" --rawfile logs "$dir/startup.log" \
            --argjson checkStatus "$check_status" --arg checks "$checks" '
            {scenario: $scenario, manifest: $manifest, kyverno: $kyverno, manifestAllowed: true,
             uid: .metadata.uid, image: .status.containerStatuses[0].imageID,
             readOnly: .spec.containers[0].securityContext.readOnlyRootFilesystem,
             ready: $ready, exitCode: $exitCode, logs: $logs, checkStatus: $checkStatus, checks: $checks}
        ' "$snapshot" >&3
        if [[ "$scenario" == baseline && ( "$ready" != true || "$check_status" != 0 || "$checks" != "$check_ok" ) ]]; then
            echo "Baseline unhealthy, skipping candidates" >&2
            return 1
        fi
        k -n "$ns" delete deployment demo --cascade=foreground --wait --timeout=45s
        k -n "$ns" get pods -l app=demo -o json | jq -e '.items | length == 0' >/dev/null
    done
}
