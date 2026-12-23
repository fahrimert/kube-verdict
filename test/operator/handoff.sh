#!/usr/bin/env bash
# Test-only stand-in for a controller. Sourced after run.sh verifies the
# disposable control cluster. The host worker creates its own separate sandbox.
request_uid() {
    k -n kv-requests get configmap demo -o json | jq -er --arg owner "$name" '
        select(.metadata.labels["kube-verdict.run"] == $owner and .immutable == true
               and .metadata.deletionTimestamp == null and .data == {"experiment":"readonly-demo"})
        | .metadata.uid | select(type == "string" and length > 0)'
}

publish() {
    local uid=$1 result=$2 patch
    # Do not update a replacement request under the same name.
    patch=$(jq -enc --arg uid "$uid" --argjson status "$result" '
        select($status.uid == $uid) | [
            {op:"test",path:"/metadata/uid",value:$uid},
            {op:"replace",path:"/metadata/annotations/kube-verdict.status",value:($status|tojson)}
        ]')
    k -n kv-requests patch configmap demo --type=json -p "$patch"
}

test_handoff() {
    local uid id current replay status worker_status=0
    k create namespace kv-requests
    k -n kv-requests create configmap demo --from-literal=experiment=readonly-demo --dry-run=client -o json |
        jq --arg owner "$name" '.immutable=true | .metadata.labels={"kube-verdict.run":$owner}
            | .metadata.annotations={"kube-verdict.status":"Pending"}' |
        k -n kv-requests create -f -
    uid=$(request_uid)
    [[ $uid =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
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
    status=$(k -n kv-requests get configmap demo -o json | jq -er '.metadata.annotations["kube-verdict.status"]')
    [[ $status == "$replay" ]]
    [[ ! -e ".tools/$id" ]]
    local remaining
    remaining=$(engine ps -aq --filter "label=io.x-k8s.kind.cluster=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine ps -aq --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine network ls -q --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    echo "Replayed $id and verified the control cluster received $status"
}
