#!/usr/bin/env bash
# Exercise only local chart rendering. Neither a kubeconfig nor Docker is needed.
set -euo pipefail

chart=charts/kube-verdict
command -v helm >/dev/null || { echo "Install Helm to check the operator chart." >&2; exit 1; }
tag=kv-01234567-89a
uid=01234567-89ab-cdef-0123-456789abcdef
values=(--set-string "controlName=$tag" --set-string "namespaceUID=$uid")
helm lint --strict "$chart" --namespace kv-requests "${values[@]}"
render() { helm template kube-verdict "$chart" "$@"; }
manifest=$(render --namespace kv-requests "${values[@]}")
grep -Fq "image: \"kube-verdict-controller:$tag\"" <<< "$manifest"
grep -Fq "\"--namespace-uid=$uid\"" <<< "$manifest"
[[ $(grep -c '^kind: ' <<< "$manifest") == 9 ]]

reject_chart() {
    local reason=$1 message
    shift
    if message=$(render "$@" 2>&1) || [[ $message != *"$reason"* ]]; then
        echo "Expected chart rejection for $reason" >&2
        return 1
    fi
}
reject_chart 'requires namespace kv-requests' --namespace default "${values[@]}"
reject_chart namespaceUID --namespace kv-requests --set-string "controlName=$tag"
reject_chart namespaceUID --namespace kv-requests "${values[@]}" --set-string namespaceUID=unknown
reject_chart controlName --namespace kv-requests "${values[@]}" --set-string controlName=latest
reject_chart image --namespace kv-requests "${values[@]}" --set-string image=other
echo "Verified chart rendering and five invalid installation inputs"
