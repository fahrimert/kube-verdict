#!/usr/bin/env bash
set -euo pipefail

# Pin all three runs to the same locally built image.
engine() {
    timeout 20s docker --host unix:///var/run/docker.sock "$@"
}
image=$(engine image inspect --format '{{.Id}}' "${1:?expected local demo image}")
[[ $(engine image inspect --format '{{.Config.User}}' "$image") == 65532:65532 ]]
echo "Testing $image as 65532:65532"

cid=
cleanup() {
    if [[ -n "$cid" ]]; then
        engine rm -f "$cid" >/dev/null
        cid=
    fi
}
trap cleanup EXIT
trap 'exit 130' INT TERM

start_case() {
    local scenario=$1 actual expected
    echo "Running $scenario"
    shift
    cid=$(engine create --pull=never --network=none --cap-drop=ALL \
        --security-opt=no-new-privileges --memory=64m --pids-limit=64 \
        "$@" "$image")
    case "$scenario" in
        baseline) expected="false 0" ;;
        read-only) expected="true 0" ;;
        read-only-with-tmp) expected="true 1" ;;
    esac
    actual=$(engine inspect --format '{{.Image}} {{.HostConfig.NetworkMode}} {{.HostConfig.ReadonlyRootfs}} {{if .HostConfig.Tmpfs}}{{len .HostConfig.Tmpfs}}{{else}}0{{end}}' "$cid")
    [[ "$actual" == "$image none $expected" ]] || { echo "Unexpected configuration: $actual" >&2; return 1; }
    if [[ "$scenario" == read-only-with-tmp ]]; then
        [[ $(engine inspect --format '{{index .HostConfig.Tmpfs "/tmp"}}' "$cid") == "$tmp_options" ]]
    fi
    engine start "$cid" >/dev/null
}

check_http() {
    local result
    for ((attempt=1; attempt<=10; attempt++)); do
        if result=$(engine exec "$cid" /demo-app -check 2>&1); then
            printf '%s\n' "$result"
            [[ "$result" == $'/healthz 200 ok\n/readyz 200 ok\n/smoke 200 ok' ]]
            return
        fi
        [[ $(engine inspect --format '{{.State.Running}}' "$cid") == true ]] || break
        sleep 0.2
    done
    printf '%s\n' "$result" >&2
    engine logs "$cid" >&2
    return 1
}

start_case baseline
check_http
cleanup

start_case read-only --read-only
code=$(engine wait "$cid")
logs=$(engine logs "$cid" 2>&1)
printf 'exit=%s %s\n' "$code" "$logs"
[[ "$code" == 1 && "$logs" == *"Demo startup failed:"*"/tmp/kube-verdict-"*"read-only file system"* ]]
cleanup

tmp_options=rw,noexec,nosuid,nodev,size=16m,mode=1777
start_case read-only-with-tmp --read-only --tmpfs "/tmp:$tmp_options"
check_http
cleanup
echo "All three Docker scenarios matched expectations."
