#!/usr/bin/env bash
# Sourced only after run.sh verifies the disposable cluster and network policy.

# Read the admitted Pod, not just the requested Deployment template.
check_live_pod() {
    jq -L test/sandbox -e --arg scenario "$1" 'include "demo"; .spec | demo_pod($scenario)' "$2" >/dev/null ||
        { echo "$1: unexpected live Pod configuration" >&2; return 1; }
}

check_candidates() {
    printf '%s\n' "$@" |
        jq -L test/sandbox -es 'include "demo"; allowed_manifests' >/dev/null
}

# Reviews read immutable Git blobs. Ordinary demo runs still use local files.
demo_input() {
    local path="deploy/demo/$1.yaml" commit=$2
    if [[ -z $commit ]]; then
        k -n "$ns" create --dry-run=client -f "$path" -o json
    else
        [[ $commit =~ ^[0-9a-f]{40}$ ]] || return 1
        git --no-replace-objects cat-file blob "$commit:$path" |
            k -n "$ns" create --dry-run=client -f - -o json
    fi
}

compare_patches() {
    local scenario deadline pod uid image_id ready restarts exit_code checks check_status manifest
    local snapshot="$dir/pod.json"
    local check_ok=$'/healthz 200 ok\n/readyz 200 ok\n/smoke 200 ok'
    local -A inputs
    local assessment expected revision samples deployment recovery
    if [[ $1 == recovery ]]; then source test/sandbox/recovery.sh; fi
    inputs[baseline]=$(demo_input baseline "${2:-}")
    local stages=(baseline candidate-a)
    if [[ $1 != single ]]; then stages+=(candidate-b); fi
    if [[ $1 == feedback || $1 == single ]]; then
        inputs[candidate-a]=$(.tools/bin/propose < deploy/proposals/candidate-a.json |
            k -n "$ns" create --dry-run=client -f - -o json) || return 41
        printf '%s\n' "${inputs[baseline]}" "${inputs[candidate-a]}" |
            jq -L test/sandbox -es 'include "demo"; allowed_initial' >/dev/null || return 41
    else
        for scenario in candidate-a candidate-b; do
            inputs[$scenario]=$(demo_input "$scenario" "${2:-}")
        done
        check_candidates "${inputs[baseline]}" "${inputs[candidate-a]}" "${inputs[candidate-b]}" || return 41
        readonly -A inputs
    fi
    for scenario in "${stages[@]}"; do
        if [[ $1 == feedback && $scenario == candidate-b ]]; then
            # No second candidate exists until the runner verifies A's failure.
            IFS= read -r -t 15 -u 4 revision || return 43
            exec 4<&-
            inputs[candidate-b]=$(printf '%s' "$revision" | .tools/bin/propose |
                k -n "$ns" create --dry-run=client -f - -o json) || return 41
            check_candidates "${inputs[baseline]}" "${inputs[candidate-a]}" "${inputs[candidate-b]}" || return 41
            readonly -A inputs
            echo "Testing the single local revision"
        fi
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
        deployment=$(printf '%s' "${inputs[$scenario]}" | k -n "$ns" create -f - -o jsonpath='{.metadata.uid}')
        [[ -n $deployment ]]
        # A Deployment restarts a crashed container immediately. Wait for a
        # backoff window so --previous refers to a stable terminated instance.
        deadline=$((SECONDS + 60))
        while true; do
            k -n "$ns" get pods -l app=demo -o json --request-timeout=5s |
                jq 'if (.items | length) > 1 then error("multiple demo pods") else .items[0] end' > "$snapshot"
            ready=$(jq -r 'any(.status.conditions[]?; .type == "Ready" and .status == "True")' "$snapshot")
            exit_code=$(jq -r '.status.containerStatuses[0] |
                select(.state.waiting.reason == "CrashLoopBackOff") |
                .lastState.terminated.exitCode // empty' "$snapshot")
            if [[ "$ready" == true || -n "$exit_code" ]]; then break; fi
            if (( SECONDS >= deadline )); then
                k -n "$ns" get events --sort-by=.metadata.creationTimestamp >&2
                echo "$scenario: timed out before readiness or restart backoff" >&2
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
        samples=null
        recovery=null
        : > "$dir/startup.log"
        if [[ -n "$exit_code" ]]; then
            local terminated
            terminated=$(jq -er '.status.containerStatuses[0].lastState.terminated.containerID | select(length > 0)' "$snapshot")
            k -n "$ns" logs "$pod" -c demo --previous --tail=5 --limit-bytes=4096 > "$dir/startup.log"
            k -n "$ns" get pod "$pod" -o json | jq -e --arg uid "$uid" --arg id "$terminated" '
                .metadata.uid == $uid and .status.containerStatuses[0].lastState.terminated.containerID == $id
            ' >/dev/null || { echo "$scenario: termination changed during log collection" >&2; return 1; }
            echo "exit=$exit_code HTTP=NOT_RUN"
        else
            check_status=0
            checks=$(k -n "$ns" exec "$pod" -c demo -- /demo-app -check 2>&1) || check_status=$?
            if [[ "$check_status" == 0 && "$checks" == "$check_ok" ]]; then
                printf '%s\n' "$checks"
                if [[ ( $1 == load || $1 == resources ) && $scenario != candidate-a ]]; then
                    jq -e '.spec.containers[0].resources.limits == {cpu:"100m",memory:"64Mi"}' "$snapshot" >/dev/null ||
                        { echo "$scenario: unexpected load test limits" >&2; return 1; }
                    echo "Measuring local /smoke requests for $scenario"
                    samples=$(k -n "$ns" exec "$pod" -c demo -- /demo-app "-$1") ||
                        { echo "$scenario: incomplete load probe" >&2; return 44; }
                fi
            else
                echo "HTTP check did not complete successfully (status $check_status)" >&2
            fi
            # Reject a restart or replacement during the smoke and load checks.
            k -n "$ns" get pod "$pod" -o json | jq -e --arg uid "$uid" --arg image "$image_id" '
                .metadata.uid == $uid and .status.containerStatuses[0].restartCount == 0
                and .status.containerStatuses[0].imageID == $image
                and any(.status.conditions[]?; .type == "Ready" and .status == "True")
            ' >/dev/null || { echo "$scenario: unstable Pod" >&2; return 1; }
            if [[ $1 == recovery && $scenario != candidate-a && $check_status == 0 && $checks == "$check_ok" ]]; then
                recovery=$(recover_demo "$scenario" "$deployment" "$pod" "$uid" "$image_id") ||
                    { echo "$scenario: could not verify Pod recovery" >&2; return 45; }
            fi
        fi
        jq -c --arg scenario "$scenario" --argjson ready "$ready" --arg manifest "$manifest" --argjson kyverno "$assessment" \
            --argjson exitCode "${exit_code:-null}" --rawfile logs "$dir/startup.log" \
            --argjson checkStatus "$check_status" --arg checks "$checks" --argjson samples "$samples" --argjson recovery "$recovery" '
            {scenario: $scenario, manifest: $manifest, kyverno: $kyverno, manifestAllowed: true,
             uid: .metadata.uid, image: .status.containerStatuses[0].imageID,
             readOnly: .spec.containers[0].securityContext.readOnlyRootFilesystem,
             ready: $ready, exitCode: $exitCode, logs: $logs, checkStatus: $checkStatus, checks: $checks}
             + (if $samples == null then {} else {load: $samples} end)
             + (if $recovery == null then {} else {recovery: $recovery} end)
        ' "$snapshot" >&3
        if [[ "$scenario" == baseline && ( "$ready" != true || "$check_status" != 0 || "$checks" != "$check_ok" ) ]]; then
            echo "Baseline unhealthy, skipping candidates" >&2
            return 1
        fi
        k -n "$ns" delete deployment demo --cascade=foreground --wait --timeout=45s
        k -n "$ns" get pods -l app=demo -o json | jq -e '.items | length == 0' >/dev/null
    done
}
