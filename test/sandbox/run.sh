#!/usr/bin/env bash
# Run from the repository root via make test-sandbox or the Go runner.
set -euo pipefail
mode=${1:-}
if [[ $mode == patches ]]; then
    # Reserve the original stdout for JSON observations. Keep logs separate.
    exec 3>&1 1>&2
    if [[ ${3:-} == feedback ]]; then
        # Reserve the runner's single reply for the revision step.
        exec 4<&0 </dev/null
    fi
    name=${2:-}
    [[ $name =~ ^kv-[0-9a-f]{12}$ ]] || exit 1
else
    name=kv-$(cut -c1-12 /proc/sys/kernel/random/uuid)
fi
umask 077
export LC_ALL=C
unset DOCKER_CONTEXT DOCKER_TLS_VERIFY DOCKER_CERT_PATH HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy
export DOCKER_HOST=unix:///var/run/docker.sock KIND_EXPERIMENTAL_PROVIDER=docker
node_image=kindest/node:v1.36.4@sha256:099e049362a1526b2db71494e1947aae99bd16290d7c895f2b7ea312e3cbfaed
node=$name-control-plane
context=kind-$name
ns=kube-verdict-test
export KIND_EXPERIMENTAL_DOCKER_NETWORK=$name
dir="$PWD/.tools/$name"
mkdir "$dir"
export KUBECONFIG="$dir/kubeconfig" DOCKER_CONFIG="$dir/docker"
mkdir "$DOCKER_CONFIG"
network=
target=
node_id=
worker_pid=
controller_image=

engine() { timeout 30 docker "$@"; }
kind() { timeout 240 .tools/bin/kind "$@"; }
k() {
    timeout 75 .tools/bin/kubectl --kubeconfig="$KUBECONFIG" --context="$context" \
        --cache-dir="$dir/cache" --request-timeout=65s "$@"
}
nodes() {
    engine ps -aq --no-trunc --filter "label=io.x-k8s.kind.cluster=$name"
}

cleanup() {
    local status=$?
    trap - EXIT
    trap '' INT TERM
    if [[ -n "$worker_pid" ]]; then
        kill -TERM "$worker_pid" 2>/dev/null || true
        wait "$worker_pid" || true
    fi
    if [[ -n "$controller_image" ]]; then
        [[ $(engine image inspect --format '{{.Id}}' "kube-verdict-controller:$name") == "$controller_image" ]] || exit 1
        engine image rm "kube-verdict-controller:$name" >/dev/null
    fi
    if [[ -n "$target" ]]; then
        engine rm -f "$target" >/dev/null
    fi
    if [[ -n "$network" ]]; then
        local remaining
        remaining=$(nodes)
        if [[ -n "$remaining" ]]; then
            if [[ -z "$node_id" || "$remaining" != "$node_id" ]]; then
                echo "Unverified nodes for $name. Inspect $dir before cleanup." >&2
                exit 1
            fi
            kind delete cluster --name "$name" --kubeconfig "$KUBECONFIG"
        fi
        engine network rm "$network" >/dev/null
        remaining=$(nodes)
        [[ -z "$remaining" ]] || exit 1
    fi
    rm -rf -- "$dir"
    echo "Cleaned up $name"
    if [[ $mode == patches ]]; then
        printf '{"cleaned":"%s"}\n' "$name" >&3
    fi
    if [[ "$status" == 0 ]]; then
        echo "Sandbox checks passed for $name"
    fi
    exit "$status"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

echo "Local sandbox: $name"
engine image inspect --format '{{.Id}}' "$node_image"
if [[ $mode != control && $mode != api ]]; then
    demo_id=$(engine image inspect --format '{{.Id}}' kube-verdict-demo:local)
    # Kind imports every platform in an archive. Only export locally present amd64 layers.
    engine image save --platform linux/amd64 -o "$dir/probes.tar" kube-verdict-demo:local alpine:3.21
fi
existing=$(nodes)
[[ -z "$existing" ]] || exit 1
# Defer cancellation until we can prove which node belongs to this run.
cancelled=0
trap 'cancelled=1' INT TERM
network=$(engine network create --label "kube-verdict.run=$name" "$name")
(( cancelled == 0 )) || exit 130
kind create cluster --name "$name" --image "$node_image" --kubeconfig "$KUBECONFIG" --wait 120s

# Validate the local node and its API port before making any Kubernetes request.
candidate=$(engine container inspect --format '{{.Id}}' "$node")
[[ $(nodes) == "$candidate" ]]
[[ $(engine container inspect --format '{{range .NetworkSettings.Networks}}{{.NetworkID}}{{end}}' "$candidate") == "$network" ]]
node_id=$candidate
trap 'exit 130' INT TERM
(( cancelled == 0 )) || exit 130
endpoint=$(engine port "$node_id" 6443/tcp)
[[ "$endpoint" =~ ^127\.0\.0\.1:[0-9]+$ ]]
[[ $(k config current-context) == "$context" ]]
[[ $(k config view --minify -o jsonpath='{.clusters[0].cluster.server}') == "https://$endpoint" ]]
[[ $(k get nodes -o name) == "node/$node" ]]
echo "Verified $context at $endpoint"

if [[ $mode == control || $mode == api ]]; then
    source test/operator/api.sh
    setup_api
    if [[ $mode == api ]]; then
        test_api
    else
        source test/operator/handoff.sh
        test_handoff
    fi
    exit 0
fi

kind load image-archive --name "$name" "$dir/probes.tar"
for space in kv-control "$ns"; do
    k create namespace "$space"
    k label namespace "$space" pod-security.kubernetes.io/enforce=restricted
    k -n "$space" create -f test/sandbox/probe.yaml
    k -n "$space" wait --for=condition=Ready pod/probe --timeout=60s || {
        k -n "$space" describe pod probe >&2
        exit 1
    }
    k -n "$space" exec probe -c client -- test ! -e /var/run/secrets/kubernetes.io/serviceaccount/token
    echo "$space: no mounted service account token"
done

# The external endpoint is synthetic and stays on this run's Docker bridge.
target=$(engine create --label "kube-verdict.run=$name" --network "$name" --pull=never --cap-drop=ALL --security-opt=no-new-privileges \
    --read-only --tmpfs /tmp:rw,noexec,nosuid,nodev,size=16m,mode=1777 "$demo_id")
engine start "$target" >/dev/null
outside=$(engine inspect --format '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$target")
inside=$(k -n "$ns" get pod probe -o jsonpath='{.status.podIP}')
[[ -n "$inside" && -n "$outside" ]]

# A kubectl failure is never evidence of a network block.
request() {
    k -n "$1" exec probe -c client -- sh -c '
        if body=$(timeout 5 wget -T 2 -O /dev/null "http://$1:8080/smoke" 2>&1); then
            echo reachable
        else
            case "$body" in
                *"timed out"*|*"refused"*|*"unreachable"*) echo blocked ;;
                *) echo "$body" >&2; exit 1 ;;
            esac
        fi' sh "$2"
}
expect() {
    local result
    result=$(request "$1" "$2")
    echo "$1 -> $2: $result (expected $3)"
    [[ "$result" == "$3" ]]
}
expect kv-control "$outside" reachable
expect kv-control "$inside" reachable
expect "$ns" "$outside" reachable
k -n "$ns" create -f test/sandbox/deny.yaml
for attempt in {1..10}; do
    result=$(request "$ns" "$outside")
    [[ "$result" == blocked ]] && break
    sleep 1
done
expect "$ns" "$outside" blocked
expect kv-control "$inside" blocked
expect kv-control "$outside" reachable
k -n "$ns" exec probe -c server -- /demo-app -check

if [[ $mode == patches ]]; then
    # Keep the verified namespace and default-deny policy, but remove its probe.
    k -n "$ns" delete pod probe --grace-period=3 --wait --timeout=45s
    source test/sandbox/patches.sh
    compare_patches "${3:-fixed}" "${4:-}"
fi
