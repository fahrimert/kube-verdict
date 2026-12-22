package validation

import (
	"strings"
	"testing"
)

// Reproduce the observations recorded in docs/experiments/readonly-root-filesystem.md.
const demoDigest = "sha256:2c25e2d5468fee176828c6645001767de520d3015898ec3804cda0477b2728c7"

func healthyComparison() Evidence {
	return Evidence{
		EnvironmentVerified: true,
		CandidateApplied:    true,
		Baseline:            Observation{ImageDigest: demoDigest, Policy: Failed, Readiness: Passed, Smoke: Passed},
		Candidate:           Observation{ImageDigest: demoDigest, Policy: Passed, Readiness: Passed, Smoke: Passed},
	}
}

func startupFailure() Evidence {
	e := healthyComparison()
	exit := 1
	e.Candidate.Readiness = Failed
	e.Candidate.Smoke = NotRun
	e.Candidate.StartupExitCode = &exit
	e.Candidate.ReadOnlyTempError = true
	return e
}

func TestEvaluate(t *testing.T) {
	for _, tc := range []struct {
		name     string
		evidence Evidence
		change   func(*Evidence)
		want     Verdict
	}{
		{"M1.6 A read-only tmp", startupFailure(), nil, Fail},
		{"M1.6 B writable emptyDir", healthyComparison(), nil, Pass},
		{"policy violation despite healthy app", healthyComparison(), func(e *Evidence) { e.Candidate.Policy = Failed }, Fail},
		{"confirmed smoke failure", healthyComparison(), func(e *Evidence) { e.Candidate.Smoke = Failed }, Fail},
		{"empty evidence", Evidence{}, nil, Inconclusive},
		{"infrastructure failure", healthyComparison(), func(e *Evidence) { e.EnvironmentVerified = false }, Inconclusive},
		{"unhealthy baseline", healthyComparison(), func(e *Evidence) { e.Baseline.Readiness = Failed }, Inconclusive},
		{"baseline smoke missing", healthyComparison(), func(e *Evidence) { e.Baseline.Smoke = NotRun }, Inconclusive},
		{"baseline smoke failed before A", startupFailure(), func(e *Evidence) { e.Baseline.Smoke = Failed }, Inconclusive},
		{"baseline already compliant", healthyComparison(), func(e *Evidence) { e.Baseline.Policy = Passed }, Inconclusive},
		{"baseline startup error", healthyComparison(), func(e *Evidence) { e.Baseline.ReadOnlyTempError = true }, Inconclusive},
		{"unverified candidate", healthyComparison(), func(e *Evidence) { e.CandidateApplied = false }, Inconclusive},
		{"different image", healthyComparison(), func(e *Evidence) { e.Candidate.ImageDigest = "sha256:" + strings.Repeat("a", 64) }, Inconclusive},
		{"missing digests", healthyComparison(), func(e *Evidence) { e.Baseline.ImageDigest, e.Candidate.ImageDigest = "", "" }, Inconclusive},
		{"identical tags only", healthyComparison(), func(e *Evidence) { e.Baseline.ImageDigest, e.Candidate.ImageDigest = "demo:local", "demo:local" }, Inconclusive},
		{"missing policy", healthyComparison(), func(e *Evidence) { e.Candidate.Policy = "" }, Inconclusive},
		{"readiness timeout", healthyComparison(), func(e *Evidence) { e.Candidate.Readiness = Failed; e.Candidate.Smoke = NotRun }, Inconclusive},
		{"skipped smoke", healthyComparison(), func(e *Evidence) { e.Candidate.Smoke = NotRun }, Inconclusive},
		{"exit without cause", startupFailure(), func(e *Evidence) { e.Candidate.ReadOnlyTempError = false }, Inconclusive},
		{"log without exit", startupFailure(), func(e *Evidence) { e.Candidate.StartupExitCode = nil }, Inconclusive},
		{"unexplained exit code", startupFailure(), func(e *Evidence) { *e.Candidate.StartupExitCode = 137 }, Inconclusive},
		{"startup error contradicts smoke", startupFailure(), func(e *Evidence) { e.Candidate.Smoke = Passed }, Inconclusive},
		{"startup error contradicts readiness", startupFailure(), func(e *Evidence) { e.Candidate.Readiness = Passed }, Inconclusive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := tc.evidence
			if tc.change != nil {
				tc.change(&e)
			}
			got := Evaluate(e)
			if got.Verdict != tc.want || strings.TrimSpace(got.Reason) == "" {
				t.Fatalf("got %+v, want %s with a reason", got, tc.want)
			}
			t.Log(got.Verdict, got.Reason)
		})
	}
}

func TestOnlyCompleteChecksCanPass(t *testing.T) {
	values := []Check{"", NotRun, Failed, Passed, "unexpected"}
	for _, policy := range values {
		for _, readiness := range values {
			for _, smoke := range values {
				e := healthyComparison()
				e.Candidate.Policy = policy
				e.Candidate.Readiness = readiness
				e.Candidate.Smoke = smoke
				wantPass := policy == Passed && readiness == Passed && smoke == Passed
				if got := Evaluate(e); (got.Verdict == Pass) != wantPass {
					t.Errorf("candidate %+v: unexpected decision %+v", e.Candidate, got)
				}
			}
		}
	}
}
