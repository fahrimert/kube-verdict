#!/usr/bin/env bash
# Run from the repository root via make test-e2e. Each runner owns its sandbox.
set -euo pipefail
umask 077
unset DOCKER_CONTEXT DOCKER_TLS_VERIFY DOCKER_CERT_PATH
root=$PWD
work=$(mktemp -d "$root/.tools/e2e.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
export DOCKER_CONFIG="$work/docker"
mkdir "$DOCKER_CONFIG"

fail() { echo "E2E failed: $*" >&2; exit 1; }

# Query Docker independently of the runner's cleanup acknowledgement.
check_removed() {
    local id=$1 remaining
    shift
    remaining=$(timeout 30 docker --host unix:///var/run/docker.sock "$@")
    [[ -z "$remaining" ]] || fail "$id still has resources: $remaining"
}

run_case() {
    local dir=$1 expected_status=$2 status=0 output evidence markdown
    output=$(cd "$dir" && .tools/bin/runner) || status=$?
    printf '%s\n' "$output"
    # Identify this invocation explicitly, even if older reports exist.
    [[ $output =~ ^Evidence:\ reports/(kv-[0-9a-f]{12})/ ]] ||
        fail "runner did not publish a report"
    run_id=${BASH_REMATCH[1]}
    evidence="reports/$run_id/evidence.json"
    markdown="reports/$run_id/report.md"
    [[ $output == "Evidence: $markdown and $evidence"* ]] || fail "mismatched report paths"

    check_removed "$run_id" ps -aq --filter "label=io.x-k8s.kind.cluster=$run_id"
    check_removed "$run_id" ps -aq --filter "label=kube-verdict.run=$run_id"
    check_removed "$run_id" network ls -q --filter "label=kube-verdict.run=$run_id"
    [[ ! -e ".tools/$run_id" ]] || fail "$run_id still has a workspace"
    [[ $status == "$expected_status" ]] || fail "$run_id returned $status, expected $expected_status"

    jq -e --arg id "$run_id" '
        .run_id == $id and .cleanup == "VERIFIED" and
        .resilience == "NOT_RUN" and .cost == "NOT_RUN" and
        ([.scenarios[].name] == ["baseline","candidate-a","candidate-b"]) and
        all(.scenarios[] | select(.manifest_digest != "UNKNOWN");
            .manifest_allowed=="PASSED" and .kyverno.source=="kyverno" and
            .kyverno.policy=="kv-require-readonly-root" and .kyverno.target.name=="demo" and
            .kyverno.target.namespace=="kube-verdict-test" and .kyverno.manifest_digest==.manifest_digest and
            .kyverno.policy_result==(if .name=="baseline" then "fail" else "pass" end))
    ' "$evidence" >/dev/null || fail "$run_id has incomplete evidence"

    grep -Fq "$run_id" "$markdown" && grep -Fq 'Cleanup **VERIFIED**' "$markdown" ||
        fail "$run_id Markdown identity or cleanup mismatch"
    local row rows
    rows=$(jq -er '.scenarios[] | "| \(.name) | \(.manifest_allowed) | \(.kyverno.policy_result // "UNKNOWN") | \(.policy) | \(.readiness) | \(.http_smoke) | **\(.verdict // "Reference")** |"' "$evidence")
    while IFS= read -r row; do
        grep -Fxq "$row" "$markdown" || fail "$run_id Markdown is missing $row"
    done <<< "$rows"
    echo "$run_id: report formats agree and no test resources remain"
}

echo '=== Run the checked-in demo manifests ==='
run_case "$root" 0
first=$run_id

echo '=== Reproduce both patches from local proposals in a new cluster ==='
ln -s "$root/.tools" "$root/test" "$root/config" "$root/reports" "$work/"
mkdir -p "$work/deploy/demo"
cp deploy/demo/baseline.yaml "$work/deploy/demo/"
for scenario in candidate-a candidate-b; do
    .tools/bin/propose < "deploy/proposals/$scenario.json" > "$work/deploy/demo/$scenario.yaml"
done
run_case "$work" 0
second=$run_id
[[ $first != "$second" ]] || fail "reused cluster name"
jq -es -f test/e2e/compare.jq "reports/$first/evidence.json" "reports/$second/evidence.json" >/dev/null ||
    fail "expected matching evidence with A=FAIL and B=PASS"
echo "$first and $second: same inputs, measurements and verdicts"

# Keep the production runner and sandbox unchanged. Only the temporary
# Deployment copies get a malformed listen address. The probe stays healthy.
echo '=== Unhealthy baseline must stop the comparison ==='
for scenario in baseline candidate-a candidate-b; do
    sed '/^          image: kube-verdict-demo:local$/a\          args: ["-listen=invalid"]' \
        "deploy/demo/$scenario.yaml" > "$work/deploy/demo/$scenario.yaml"
    grep -Fq 'args: ["-listen=invalid"]' "$work/deploy/demo/$scenario.yaml" ||
        fail "could not prepare $scenario"
done
run_case "$work" 1
[[ $run_id != "$first" && $run_id != "$second" ]] || fail "reused cluster name"
jq -e '
    .run_error == "Baseline health was not confirmed. Candidates were skipped." and
    (.scenarios[0] | .readiness == "FAILED" and .startup_exit_code == 1 and .http_smoke == "NOT_RUN") and
    all(.scenarios[1:][]; .verdict == "INCONCLUSIVE" and .manifest_digest == "UNKNOWN" and
        .policy == "UNKNOWN" and .readiness == "UNKNOWN" and .http_smoke == "UNKNOWN")
' "reports/$run_id/evidence.json" >/dev/null || fail "unexpected unhealthy baseline result"
echo "$run_id: unhealthy baseline, both candidates INCONCLUSIVE"

assert_blocked() {
    run_case "$work" 1
    jq -e '
        .run_error == "Deployment changes were outside the demo allowlist." and
        all(.scenarios[]; .manifest_digest == "UNKNOWN" and .kyverno == null and .readiness == "UNKNOWN") and
        all(.scenarios[1:][]; .verdict == "INCONCLUSIVE")
    ' "reports/$run_id/evidence.json" >/dev/null || fail "unexpected result for disallowed settings"
    echo "$run_id: disallowed change blocked before deployment"
}

# A read-only root still passes the target rule with this unrelated writable
# path. The manifest allowlist must stop it before any Deployment is created.
echo '=== Reject a writable mount outside /tmp ==='
cp deploy/demo/{baseline,candidate-a}.yaml "$work/deploy/demo/"
sed 's@mountPath: /tmp$@mountPath: /unexpected@' deploy/demo/candidate-b.yaml > "$work/deploy/demo/candidate-b.yaml"
grep -Fq 'mountPath: /unexpected' "$work/deploy/demo/candidate-b.yaml" || fail "could not prepare mount change"
assert_blocked

# A relative diff alone would miss this change in the common Pod template.
echo '=== Reject a group change shared by all three manifests ==='
for scenario in baseline candidate-a candidate-b; do
    sed 's/runAsGroup: 65532$/runAsGroup: 65531/' "deploy/demo/$scenario.yaml" > "$work/deploy/demo/$scenario.yaml"
    grep -Fq 'runAsGroup: 65531' "$work/deploy/demo/$scenario.yaml" || fail "could not prepare group change"
done
assert_blocked
echo 'KubeVerdict end-to-end checks passed.'
