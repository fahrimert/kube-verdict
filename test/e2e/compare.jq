# Ignore only per-run identity and timing. Identical wrong outcomes must fail.
def expected:
    (.run_error == null) and
    ([.scenarios[].kyverno.policy_result] == ["fail","pass","pass"]) and
    all(.scenarios[]; .manifest_allowed == "PASSED" and .kyverno.manifest_digest == .manifest_digest) and
    (.scenarios | map([.name, .policy, .readiness, .http_smoke, .verdict]) == [
        ["baseline",    "FAILED", "PASSED", "PASSED",  null],
        ["candidate-a", "PASSED", "FAILED", "NOT_RUN", "FAIL"],
        ["candidate-b", "PASSED", "PASSED", "PASSED",  "PASS"]
    ]) and
    (.scenarios[1] | .startup_exit_code == 1 and (.startup_error | contains("Read-only filesystem"))) and
    (all(.scenarios[]; .manifest_digest | test("^sha256:[0-9a-f]{64}$"))) and
    ([.scenarios[].manifest_digest] | unique | length == 3) and
    ([.scenarios[].image_digest] | unique | length == 1 and (.[0] | test("^sha256:[0-9a-f]{64}$")));

length == 2 and all(.[]; expected) and
(.[0].run_id != .[1].run_id) and
(map(del(.run_id, .started_at, .finished_at)) | .[0] == .[1])
