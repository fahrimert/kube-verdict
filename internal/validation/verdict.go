// Package validation evaluates evidence from the read-only root filesystem experiment.
package validation

import "regexp"

var imageDigest = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

type Verdict string

const (
	Pass         Verdict = "PASS"
	Fail         Verdict = "FAIL"
	Inconclusive Verdict = "INCONCLUSIVE"
)

type Decision struct {
	Verdict Verdict
	Reason  string
}

// A failed check requires an observed negative result. Leave missing or
// unreliable measurements at the zero value. NotRun means deliberately skipped.
type Check string

const (
	Passed Check = "PASSED"
	Failed Check = "FAILED"
	NotRun Check = "NOT_RUN"
)

type Observation struct {
	ImageDigest string // Runtime image digest, without a registry or tag.
	Policy      Check  // Read-only root and only permitted writable mounts.
	Readiness   Check  // Final Pod readiness, not individual probe warnings.
	Smoke       Check  // Verified HTTP status and response body.

	// Only set these for a termination observed during startup.
	StartupExitCode   *int
	ReadOnlyTempError bool // Confirmed read-only filesystem error creating a file in /tmp.
}

type Evidence struct {
	// The runner must verify isolation and comparable test conditions.
	EnvironmentVerified bool
	CandidateApplied    bool // The live Pod matches the intended candidate.
	Baseline            Observation
	Candidate           Observation
}

// Evaluate compares one candidate with a baseline that exhibits the target
// violation. A verdict applies only to these policy and runtime checks.
func Evaluate(e Evidence) Decision {
	b, c := e.Baseline, e.Candidate
	switch {
	case !e.EnvironmentVerified:
		return Decision{Inconclusive, "Test environment or measurements were not verified."}
	case b.Policy != Failed:
		return Decision{Inconclusive, "The baseline did not establish the target violation."}
	case b.Readiness != Passed || b.Smoke != Passed || b.StartupExitCode != nil || b.ReadOnlyTempError:
		return Decision{Inconclusive, "The baseline was not confirmed healthy."}
	case !e.CandidateApplied:
		return Decision{Inconclusive, "The candidate was not verified on the live Pod."}
	case !imageDigest.MatchString(b.ImageDigest) || b.ImageDigest != c.ImageDigest:
		return Decision{Inconclusive, "Runtime image digests are missing, invalid or different."}
	case c.Policy != Passed && c.Policy != Failed:
		return Decision{Inconclusive, "The candidate policy result is missing or invalid."}
	case c.StartupExitCode != nil || c.ReadOnlyTempError:
		// The demo exits before opening its HTTP port in this specific case.
		if c.StartupExitCode != nil && *c.StartupExitCode == 1 && c.ReadOnlyTempError &&
			c.Readiness == Failed && c.Smoke == NotRun {
			return Decision{Fail, "The demo exited during startup because /tmp was read-only."}
		}
		return Decision{Inconclusive, "Startup evidence is incomplete, inconsistent or unexplained."}
	case c.Readiness != Passed:
		return Decision{Inconclusive, "The candidate did not establish readiness."}
	case c.Smoke != Passed && c.Smoke != Failed:
		return Decision{Inconclusive, "The candidate smoke result is missing or invalid."}
	case c.Policy == Failed:
		return Decision{Fail, "The candidate failed the target filesystem policy."}
	case c.Smoke == Failed:
		return Decision{Fail, "The candidate failed the HTTP smoke check."}
	default:
		return Decision{Pass, "The candidate passed the filesystem policy, readiness and HTTP smoke checks."}
	}
}
