#!/usr/bin/env bash
# Test-only stand-in for a controller. setup_api installs the real CRD on the
# verified control cluster. The host worker creates its own experiment cluster.
request_uid() {
    k -n kv-requests get "$resource" demo -o json | jq -er '
        select(.metadata.deletionTimestamp == null and .metadata.generation==1 and
            .spec == {"experiment":"readonly-demo","sandboxRef":"local-kind","timeoutSeconds":600})
        | .metadata.uid | select(type=="string" and length > 0)'
}

publish() {
    local uid=$1 result=$2 patch
    # Check the identity on the server in the same operation as the status write.
    patch=$(jq -enc --arg uid "$uid" --argjson result "$result" --arg now "$(date -u +%FT%TZ)" '
        $result | select(.uid==$uid) |
        {phase, observedGeneration:1, conditions:[{
            type:"Finished", observedGeneration:1, lastTransitionTime:$now,
            status:(if .phase=="Running" then "False" else "True" end),
            reason:.phase, message:("Local experiment is " + .phase)
        }]} + (if .phase=="Running" then {} else
            {candidateA:.candidate_a, candidateB:.candidate_b, evidenceRef:.run_id} end)
        | [{op:"test",path:"/metadata/uid",value:$uid},
           {op:"add",path:"/status",value:.}]')
    k -n kv-requests patch "$resource" demo --subresource=status --type=json -p "$patch"
}

test_handoff() {
    local uid id current replay worker_status=0
    uid=$(k -n kv-requests create -f "$sample" -o jsonpath='{.metadata.uid}')
    [[ $uid =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
    [[ $(request_uid) == "$uid" ]]
    echo "Control request $uid on $name"
    .tools/bin/runner -request-uid "$uid" > "$dir/initial.json" &
    worker_pid=$!

    # Wait for the worker to claim this exact UID, never for a global count.
    for attempt in {1..60}; do
        [[ ! -s "reports/requests/$uid/run-id" ]] || break
        sleep 1
    done
    id=$(cat "reports/requests/$uid/run-id")
    [[ $id =~ ^kv-[a-f0-9]{12}$ && $id != "$name" ]]
    [[ $(request_uid) == "$uid" ]]
    current=$(.tools/bin/runner -request-uid "$uid")
    jq -e --arg uid "$uid" '.uid==$uid and .phase=="Running"' <<< "$current" >/dev/null
    publish "$uid" "$current"
    k -n kv-requests get "$resource" demo -o json | jq -e '.status.phase=="Running" and
        .status.conditions[0].status=="False" and .status.candidateA==null' >/dev/null
    echo "Concurrent delivery observed Running for $uid"

    wait "$worker_pid" || worker_status=$?
    worker_pid=
    [[ $worker_status == 0 ]]
    # Simulate a coordinator restart before it published the terminal result.
    [[ $(request_uid) == "$uid" ]]
    replay=$(.tools/bin/runner -request-uid "$uid")
    [[ $replay == "$(cat "$dir/initial.json")" ]]
    jq -e --arg id "$id" '.run_id==$id and .phase=="Completed" and
        .candidate_a=="FAIL" and .candidate_b=="PASS"' <<< "$replay" >/dev/null
    publish "$uid" "$replay"
    k -n kv-requests get "$resource" demo -o json | jq -e --arg id "$id" --arg uid "$uid" '
        .metadata.uid==$uid and .status.observedGeneration==.metadata.generation and
        .status.phase=="Completed" and .status.conditions[0].status=="True" and
        .status.evidenceRef==$id and .status.candidateA=="FAIL" and .status.candidateB=="PASS"' >/dev/null
    k -n kv-requests get "$resource" demo
    [[ ! -e ".tools/$id" ]]
    local remaining
    remaining=$(engine ps -aq --filter "label=io.x-k8s.kind.cluster=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine ps -aq --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine network ls -q --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    echo "Replayed $id and verified the control cluster received $replay"
}
