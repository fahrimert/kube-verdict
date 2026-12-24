#!/usr/bin/env bash
# The harness only submits and observes requests. The two Go processes own status.
start_controller() {
    .tools/bin/controller --control-name "$name" --namespace-uid "$1" &
    controller_pid=$!
}

test_handoff() {
    local namespace_uid uid id replay remaining
    namespace_uid=$(k get namespace kv-requests -o jsonpath='{.metadata.uid}')
    [[ -n "$namespace_uid" ]]
    start_controller "$namespace_uid"
    # A non-default timeout lets us check that the input reaches the runner.
    uid=$(k -n kv-requests create --dry-run=client -f "$sample" -o json |
        jq '.spec.timeoutSeconds=480' |
        k -n kv-requests create -f - -o jsonpath='{.metadata.uid}')
    [[ $uid =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
    k -n kv-requests wait "$resource/demo" --for=jsonpath='{.status.phase}'=Pending --timeout=40s
    .tools/bin/runner -worker -control-name "$name" -namespace-uid "$namespace_uid" &
    worker_pid=$!
    k -n kv-requests wait "$resource/demo" --for=jsonpath='{.status.phase}'=Running --timeout=40s
    id=$(k -n kv-requests get "$resource" demo -o jsonpath='{.status.worker.runID}')
    [[ $id =~ ^kv-[0-9a-f]{12}$ && $id == "$(cat "reports/requests/$uid/run-id")" ]]
    .tools/bin/runner -request-uid "$uid" | jq -e --arg uid "$uid" '.uid==$uid and .phase=="Running"' >/dev/null
    echo "Restarting controller $controller_pid during $id"
    kill -TERM "$controller_pid"
    wait "$controller_pid"
    controller_pid=
    start_controller "$namespace_uid"
    echo "Replacement controller $controller_pid, unchanged worker $worker_pid"

    # An idle wait is normal during Kind startup. Fail immediately on an API
    # error instead of retrying an arbitrary kubectl error as a timeout.
    local deadline=$((SECONDS + 820)) phase last=
    while true; do
        phase=$(k -n kv-requests get "$resource" demo -o json |
            jq -er --arg uid "$uid" 'select(.metadata.uid==$uid) | .status.phase')
        if [[ $phase != "$last" ]]; then
            echo "ValidationRun demo: $phase"
            last=$phase
        fi
        [[ $phase != Completed && $phase != Inconclusive ]] || break
        (( SECONDS < deadline )) || { echo "Experiment did not finish" >&2; return 1; }
        kill -0 "$worker_pid" "$controller_pid"
        sleep 1
    done
    k -n kv-requests get "$resource" demo
    k -n kv-requests get "$resource" demo -o json | jq -e --arg uid "$uid" --arg id "$id" '
        .metadata.uid==$uid and .status.observedGeneration==.metadata.generation and
        .status.phase=="Completed" and .status.worker==null and
        any(.status.conditions[]; .type=="Finished" and .status=="True") and
        any(.status.conditions[]; .type=="CleanupVerified" and .status=="True") and
        .status.evidenceRef==$id and .status.candidateA=="FAIL" and .status.candidateB=="PASS"' >/dev/null
    replay=$(.tools/bin/runner -request-uid "$uid")
    jq -e --arg id "$id" '.run_id==$id and .phase=="Completed" and
        .candidate_a=="FAIL" and .candidate_b=="PASS"' <<< "$replay" >/dev/null
    jq -e '.cleanup=="VERIFIED" and (.criteria | contains("8m0s for the runner"))' \
        "reports/$id/evidence.json" >/dev/null
    [[ ! -e ".tools/$id" ]]
    remaining=$(engine ps -aq --filter "label=io.x-k8s.kind.cluster=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine ps -aq --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine network ls -q --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    echo "Verified one experiment across a controller restart: $replay"
}
