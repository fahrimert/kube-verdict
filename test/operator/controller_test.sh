#!/usr/bin/env bash
# Replay Pod lists without Kubernetes. One line is one API response.
set -euo pipefail
source test/operator/handoff.sh
k() {
    local response
    IFS= read -r response || return 1
    printf '%s\n' "$response"
}

ready='{"metadata":{"uid":"new"},"spec":{"serviceAccountName":"kv-controller","volumes":[]},"status":{"conditions":[{"type":"Ready","status":"True"}]}}'
old=$(jq -c '.metadata.uid="old" | .metadata.deletionTimestamp="2026-12-31T00:00:00Z"' <<< "$ready")
pending=$(jq -c '.status.conditions[0].status="False"' <<< "$ready")
other=$(jq -c '.metadata.uid="other"' <<< "$ready")
unsafe=$(jq -c '.spec.volumes=[{"hostPath":{"path":"/tmp"}}]' <<< "$ready")
wrong=$(jq -c '.spec.serviceAccountName="kv-worker"' <<< "$ready")
pods() { printf '{"items":[%s]}\n' "$1"; }

[[ $(pods "$ready" | controller_uid) == new ]]
# Force a distinct UID in the last response to catch premature selection.
result=$({ pods "$old,$ready"; pods "$pending"; pods "$other"; } | controller_uid old)
[[ $result == other ]]
for list in "$ready,$other" "$unsafe" "$wrong"; do
    if pods "$list" | controller_uid old 2>/dev/null; then
        echo "Accepted an ambiguous or unexpected controller" >&2
        exit 1
    fi
done
if controller_uid old </dev/null 2>/dev/null; then
    echo "Accepted an API error" >&2
    exit 1
fi
echo "Verified controller selection across rollout transitions and rejected unsafe Pod lists"
