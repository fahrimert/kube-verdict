#!/usr/bin/env bash
# Sourced only in the isolated, single-deployment demo namespace.
# /proc/uptime is monotonic on the Linux host and exposes hundredths of a second.
recovery_clock_ms() {
    local uptime
    read -r uptime _ < /proc/uptime || return 1
    [[ $uptime =~ ^[0-9]+\.[0-9]{2}$ ]] || return 1
    echo $((10#${uptime/./} * 10))
}

owned_demo() {
    k -n "$ns" get deployment,replicaset,pod -o json --request-timeout=5s |
        jq -L test/sandbox -ce --arg deployment "$1" --arg uid "$2" --arg scenario "$3" --arg image "$4" '
            include "recovery"; owned_demo($deployment; $uid; $scenario; $image)'
}

recover_demo() {
    local scenario=$1 deployment=$2 pod=$3 uid=$4 image=$5
    local before rs version options start now elapsed pods next replacement new_uid after result
    [[ $ns == kube-verdict-test && $name =~ ^kv-[a-f0-9]{12}$ && $context == "kind-$name" &&
       $KUBECONFIG == "$PWD/.tools/$name/kubeconfig" && $pod =~ ^demo-[a-z0-9]+-[a-z0-9]+$ &&
       -n $deployment && -n $uid && -n $image && ( $scenario == baseline || $scenario == candidate-b ) ]] || return 1
    before=$(owned_demo "$deployment" "$uid" "$scenario" "$image") || return 1
    [[ $(jq -r '.pod' <<< "$before") == "$pod" ]] || return 1
    rs=$(jq -er '.rs' <<< "$before") || return 1
    version=$(jq -er '.version | select(type=="string" and length>0)' <<< "$before") || return 1
    # Bind the DELETE to the exact object we inspected, even across a name reuse.
    options=$(jq -cn --arg uid "$uid" --arg rv "$version" '
        {apiVersion:"v1",kind:"DeleteOptions",preconditions:{uid:$uid,resourceVersion:$rv}}') || return 1
    echo "Testing $scenario recovery after deleting verified Pod $pod" >&2
    start=$(recovery_clock_ms) || return 1
    k delete --raw="/api/v1/namespaces/kube-verdict-test/pods/$pod" --request-timeout=5s -f - <<< "$options" >/dev/null || return 1

    while true; do
        now=$(recovery_clock_ms) || return 1
        (( now - start < 60000 )) || return 1
        pods=$(k -n "$ns" get pods -o json --request-timeout=5s) || return 1
        # The terminating Pod can coexist with its replacement briefly.
        next=$(jq -c --arg uid "$uid" '
            if (.items | length) == 1 then
                .items[0] | select(.metadata.uid != $uid and
                    any(.status.conditions[]?; .type == "Ready" and .status == "True"))
            else empty end' <<< "$pods") || return 1
        [[ -z $next ]] || break
        sleep 0.25
    done
    jq -L test/sandbox -e --arg scenario "$scenario" --arg image "$image" --arg rs "$rs" '
        include "recovery"; healthy_demo($scenario; $image) and
        (.metadata.ownerReferences | length == 1) and
        (.metadata.ownerReferences[0] | .controller == true and .kind == "ReplicaSet" and .uid == $rs)
    ' <<< "$next" >/dev/null || return 1
    replacement=$(jq -er '.metadata.name' <<< "$next") || return 1
    new_uid=$(jq -er '.metadata.uid' <<< "$next") || return 1
    result=$(k -n "$ns" exec "$replacement" -c demo -- /demo-app -check) || return 1
    now=$(recovery_clock_ms) || return 1
    elapsed=$((now - start))
    [[ $result == "$check_ok" && $elapsed -gt 0 && $elapsed -le 60000 ]] || return 1
    after=$(owned_demo "$deployment" "$new_uid" "$scenario" "$image") || return 1
    [[ $(jq -r '.rs' <<< "$after") == "$rs" && $(jq -r '.pod' <<< "$after") == "$replacement" ]] || return 1
    echo "$scenario recovered on $replacement in ${elapsed} ms" >&2
    jq -cn --arg old "$uid" --arg new "$new_uid" --arg image "$image" --arg checks "$result" --argjson ms "$elapsed" '
        {original:$old,replacement:$new,image:$image,checks:$checks,elapsedMS:$ms}'
}
