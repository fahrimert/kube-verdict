#!/usr/bin/env bash
# Sourced after the launcher has verified the disposable Kind control plane.
# Do not inherit Helm API server, token, impersonation or storage overrides.
control_helm() {
    timeout 100 env -i PATH="$PATH" HOME="$dir" helm \
        --kubeconfig "$KUBECONFIG" --kube-context "$context" --namespace kv-requests "$@"
}

install_controller() {
    local image="kube-verdict-controller:$name"
    mkdir "$dir/image"
    cp .tools/bin/controller "$dir/image/controller"
    engine build --network=none --provenance=false -t "$image" -f build/controller/Dockerfile "$dir/image"
    controller_image=$(engine image inspect --format '{{.Id}}' "$image")
    engine image save --platform linux/amd64 -o "$dir/controller.tar" "$image"
    kind load image-archive --name "$name" "$dir/controller.tar"
    k label namespace kv-requests pod-security.kubernetes.io/enforce=restricted
    control_helm install kube-verdict charts/kube-verdict --wait --timeout 75s \
        --set-string "controlName=$name" --set-string "namespaceUID=$1"
    k -n kv-requests rollout status deployment/kv-controller --timeout=55s
    k -n kv-requests get deployment kv-controller -o json |
        jq -e --arg image "$image" --arg uid "$1" '
            .metadata.annotations["meta.helm.sh/release-name"]=="kube-verdict" and
            .spec.template.spec.serviceAccountName=="kv-controller" and
            (.spec.template.spec.containers | length)==1 and
            (.spec.template.spec.containers[0] |
                .image==$image and .imagePullPolicy=="Never" and
                .args==["--namespace-uid="+$uid] and
                .securityContext.readOnlyRootFilesystem==true and
                .securityContext.allowPrivilegeEscalation==false)' >/dev/null
    # Export only the endpoint and public CA. The worker has no admin fallback.
    k config view --minify --raw -o json | jq 'del(.users, .contexts[].context.user)' > "$dir/worker.conf"
    k -n kv-requests create token kv-worker --duration=30m > "$dir/worker.token"
}

uninstall_controller() {
    local remaining
    kill -TERM "$worker_pid"
    wait "$worker_pid"
    worker_pid=
    # Never remove the reconciler while a request might still need its finalizer.
    k -n kv-requests get "$resource" -o json | jq -e '.items==[]' >/dev/null
    control_helm uninstall kube-verdict --wait --timeout 75s
    remaining=$(k -n kv-requests get --ignore-not-found -o name \
        deployment/kv-controller serviceaccount/kv-controller serviceaccount/kv-worker \
        role/kv-controller role/kv-worker rolebinding/kv-controller rolebinding/kv-worker \
        clusterrole/kv-check-namespace clusterrolebinding/kv-check-namespace)
    [[ -z "$remaining" ]]
    k get "crd/$resource" -o name
    [[ $(k get namespace kv-requests -o jsonpath='{.metadata.uid}') == "$1" ]]
    echo "Verified Helm uninstall, preserved CRD and namespace"
}

permission() {
    local account=$1 expected=$2 actual code=0
    shift 2
    actual=$(k -n kv-requests auth can-i --as="system:serviceaccount:kv-requests:$account" "$@") || code=$?
    if [[ $actual != "$expected" || ( $expected == yes && $code != 0 ) || ( $expected == no && $code != 1 ) ]]; then
        echo "Unexpected permission for $account $*: $actual (exit $code)" >&2
        return 1
    fi
}

test_permissions() {
    local account
    for account in kv-controller kv-worker; do
        permission "$account" yes get namespaces/kv-requests
        permission "$account" no get namespaces/default
        permission "$account" yes get "$resource"
        permission "$account" yes list "$resource"
        permission "$account" yes update "$resource" --subresource=status
        permission "$account" no delete "$resource"
        permission "$account" no list "$resource" --namespace=default
        permission "$account" no create "$resource"
        permission "$account" no get secrets
        permission "$account" no list secrets
        permission "$account" no create deployments.apps
        permission "$account" no create pods
        permission "$account" no create rolebindings
    done
    permission kv-controller yes watch "$resource"
    permission kv-controller yes update "$resource"
    permission kv-worker no watch "$resource"
    permission kv-worker no update "$resource"
    permission kv-worker no patch "$resource"
    echo "Verified controller and worker permissions"
}

# Rollout status can finish while the known old Pod is still listed.
# Wait for it to disappear. Never choose between two possible replacements.
controller_uid() {
    local previous=${1:-} deadline=$((SECONDS + 45)) uid
    while true; do
        uid=$(k -n kv-requests get pod -l app=kv-controller -o json |
            jq -er --arg old "$previous" '
                .items |
                if type != "array" or any(.[];
                    (.metadata.uid | type != "string" or length == 0) or
                    .spec.serviceAccountName != "kv-controller" or
                    any(.spec.volumes[]?; has("hostPath")))
                then error("Unexpected controller Pod identity or mount")
                elif (map(select(.metadata.uid != $old)) | length) > 1
                then error("Multiple possible controller Pods")
                elif length == 1 and .[0].metadata.uid != $old and
                    .[0].metadata.deletionTimestamp == null and
                    any(.[0].status.conditions[]?; .type=="Ready" and .status=="True")
                then .[0].metadata.uid
                else "waiting" end') || return 1
        if [[ $uid != waiting ]]; then
            printf '%s\n' "$uid"
            return 0
        fi
        (( SECONDS < deadline )) || { echo "Timed out waiting for a single Ready controller Pod" >&2; return 1; }
        sleep 1
    done
}

start_worker() {
    .tools/bin/runner -worker -control-name "$name" -namespace-uid "$1" &
    worker_pid=$!
}

test_handoff() {
    local namespace_uid uid id replay pod_uid
    namespace_uid=$(k get namespace kv-requests -o jsonpath='{.metadata.uid}')
    [[ $namespace_uid =~ ^[0-9a-f-]{36}$ ]]
    install_controller "$namespace_uid"
    test_permissions
    pod_uid=$(controller_uid)
    # A non-default timeout lets us check that the input reaches the runner.
    uid=$(k -n kv-requests create --dry-run=client -f "$sample" -o json |
        jq '.spec.timeoutSeconds=480' |
        k -n kv-requests create -f - -o jsonpath='{.metadata.uid}')
    [[ $uid =~ ^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$ ]]
    k -n kv-requests wait "$resource/demo" --for=jsonpath='{.status.phase}'=Pending --timeout=40s
    start_worker "$namespace_uid"
    k -n kv-requests wait "$resource/demo" --for=jsonpath='{.status.phase}'=Running --timeout=40s
    id=$(k -n kv-requests get "$resource" demo -o jsonpath='{.status.worker.runID}')
    [[ $id =~ ^kv-[0-9a-f]{12}$ && $id == "$(cat "reports/requests/$uid/run-id")" ]]
    .tools/bin/runner -request-uid "$uid" | jq -e --arg uid "$uid" '.uid==$uid and .phase=="Running"' >/dev/null
    echo "Restarting controller Pod $pod_uid during $id"
    k -n kv-requests rollout restart deployment/kv-controller
    k -n kv-requests rollout status deployment/kv-controller --timeout=55s
    local replacement
    replacement=$(controller_uid "$pod_uid")
    [[ $replacement != "$pod_uid" ]]
    echo "Replacement controller Pod $replacement, unchanged worker $worker_pid"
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
        kill -0 "$worker_pid"
        sleep 1
    done
    k -n kv-requests get "$resource" demo
    k -n kv-requests describe "$resource" demo
    k -n kv-requests get "$resource" demo -o json | jq -e --arg uid "$uid" --arg id "$id" '
        .metadata.uid==$uid and .status.observedGeneration==.metadata.generation and
        .status.phase=="Completed" and .status.worker==null and
        any(.status.conditions[]; .type=="Finished" and .status=="True") and
        any(.status.conditions[]; .type=="CleanupVerified" and .status=="True") and
        .status.evidenceRef==$id and .status.candidateA=="FAIL" and .status.candidateB=="PASS"' >/dev/null
    replay=$(.tools/bin/runner -request-uid "$uid")
    jq -e --arg id "$id" '.run_id==$id and .phase=="Completed" and
        .candidate_a=="FAIL" and .candidate_b=="PASS"' <<< "$replay" >/dev/null
    jq -e '.cleanup=="VERIFIED" and (.criteria | contains("8m0s for the runner")) and
        [.scenarios[].kyverno.policy_result]==["fail","pass","pass"] and
        all(.scenarios[]; .manifest_allowed=="PASSED" and .kyverno.manifest_digest==.manifest_digest)' \
        "reports/$id/evidence.json" >/dev/null
    check_cleanup "$id"
    echo "Verified one experiment across a controller restart: $replay"
    k -n kv-requests delete "$resource/demo" --timeout=30s
    test_worker_restart "$namespace_uid"
    test_cancellation
    uninstall_controller "$namespace_uid"
}

check_cleanup() {
    local id=$1 remaining
    [[ ! -e ".tools/$id" ]]
    remaining=$(engine ps -aq --filter "label=io.x-k8s.kind.cluster=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine ps -aq --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
    remaining=$(engine network ls -q --filter "label=kube-verdict.run=$id")
    [[ -z "$remaining" ]]
}

wait_for_sandbox() {
    local id=$1 deadline=$((SECONDS + 180))
    until [[ -s ".tools/$id/kubeconfig" ]]; do
        (( SECONDS < deadline )) || return 1
        kill -0 "$worker_pid"
        sleep 1
    done
}

test_worker_restart() {
    local uid id replay code=0
    uid=$(k -n kv-requests create -f "$sample" -o jsonpath='{.metadata.uid}')
    k -n kv-requests wait "$resource/demo" --for=jsonpath='{.status.phase}'=Running --timeout=40s
    id=$(k -n kv-requests get "$resource/demo" -o jsonpath='{.status.worker.runID}')
    [[ $id =~ ^kv-[0-9a-f]{12}$ && $id == "$(cat "reports/requests/$uid/run-id")" ]]
    wait_for_sandbox "$id"
    echo "Stopping worker during $id before it can publish a result"
    kill -TERM "$worker_pid"
    wait "$worker_pid"
    worker_pid=
    check_cleanup "$id"
    jq -e --arg id "$id" '.run_id==$id and .cleanup=="VERIFIED" and
        .run_error=="Experiment cancelled before completion." and
        .scenarios[1].verdict=="INCONCLUSIVE" and .scenarios[2].verdict=="INCONCLUSIVE"' \
        "reports/$id/evidence.json" >/dev/null
    [[ -s "reports/requests/$uid/evidence.sha256" ]]
    # Only the restarted worker can deliver the outstanding receipt.
    k -n kv-requests get "$resource/demo" -o json | jq -e --arg uid "$uid" --arg id "$id" '
        .metadata.uid==$uid and .status.worker.runID==$id and .status.worker.cleanupVerified!=true and
        .status.evidenceRef==null and .status.candidateA==null and .status.candidateB==null' >/dev/null
    start_worker "$1"
    k -n kv-requests wait "$resource/demo" --for=condition=Finished --timeout=40s
    k -n kv-requests get "$resource/demo"
    k -n kv-requests get "$resource/demo" -o json | jq -e --arg uid "$uid" --arg id "$id" '
        .metadata.uid==$uid and .status.phase=="Inconclusive" and .status.evidenceRef==$id and
        .status.worker==null and .status.candidateA=="INCONCLUSIVE" and .status.candidateB=="INCONCLUSIVE" and
        any(.status.conditions[]; .type=="CleanupVerified" and .status=="True")' >/dev/null
    [[ $(cat "reports/requests/$uid/run-id") == "$id" ]]
    replay=$(.tools/bin/runner -request-uid "$uid") || code=$?
    [[ $code == 1 ]]
    jq -e --arg uid "$uid" --arg id "$id" '.uid==$uid and .run_id==$id and .phase=="Inconclusive" and
        .cleanup_verified==true and .candidate_a=="INCONCLUSIVE" and .candidate_b=="INCONCLUSIVE"' <<< "$replay" >/dev/null
    check_cleanup "$id"
    k -n kv-requests delete "$resource/demo" --timeout=30s
    echo "Verified worker restart without rerunning the experiment: $replay"
}

test_cancellation() {
    local uid id deadline
    uid=$(k -n kv-requests create -f "$sample" -o jsonpath='{.metadata.uid}')
    k -n kv-requests wait "$resource/demo" --for=jsonpath='{.status.phase}'=Running --timeout=40s
    id=$(k -n kv-requests get "$resource/demo" -o jsonpath='{.status.worker.runID}')
    [[ $id =~ ^kv-[0-9a-f]{12}$ && $id == "$(cat "reports/requests/$uid/run-id")" ]]
    # Keep the finalizer observable even after a fast teardown.
    k -n kv-requests scale deployment/kv-controller --replicas=0
    k -n kv-requests wait --for=delete pod -l app=kv-controller --timeout=45s
    wait_for_sandbox "$id"
    echo "Deleting active request $uid during $id"
    k -n kv-requests delete "$resource/demo" --wait=false
    deadline=$((SECONDS + 300))
    while true; do
        local stage
        stage=$(k -n kv-requests get "$resource/demo" -o json | jq -er --arg uid "$uid" --arg id "$id" '
            select(.metadata.uid==$uid and .metadata.deletionTimestamp!=null and
                (.metadata.finalizers | index("kubeverdict.fahrimert.github.io/cleanup"))!=null and
                .status.worker.runID==$id) |
            if .status.worker.cleanupVerified==true and .status.worker.stage=="Error" then "cleaned" else "waiting" end')
        [[ $stage != cleaned ]] || break
        (( SECONDS < deadline )) || return 1
        sleep 1
    done
    jq -e --arg id "$id" '.run_id==$id and .cleanup=="VERIFIED" and
        .scenarios[1].verdict=="INCONCLUSIVE" and .scenarios[2].verdict=="INCONCLUSIVE"' \
        "reports/$id/evidence.json" >/dev/null
    check_cleanup "$id"
    k -n kv-requests scale deployment/kv-controller --replicas=1
    k -n kv-requests wait --for=delete "$resource/demo" --timeout=55s
    echo "Verified cancellation, cleanup and finalizer release after restart for $id"
}
