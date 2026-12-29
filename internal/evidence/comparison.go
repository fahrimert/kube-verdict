package evidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/fahrimert/kube-verdict/internal/proposal"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

type outcome struct {
	RunID    string             `json:"run_id"`
	Attempts int                `json:"attempts"`
	First    validation.Verdict `json:"first_verdict"`
	Final    validation.Verdict `json:"final_verdict"`
}

func summarize(r Report) outcome {
	attempts := len(r.Scenarios) - 1
	return outcome{r.RunID, attempts, r.Scenarios[1].Verdict, r.Scenarios[attempts].Verdict}
}

// Reuse the verdict rules to check that each reported outcome is backed by
// the recorded measurements, including any failed revision.
func measured(s Scenario) validation.Observation {
	return validation.Observation{
		ImageDigest: s.Image, Policy: s.Policy, Readiness: s.Readiness, Smoke: s.HTTP,
		StartupExitCode: s.Exit, ReadOnlyTempError: s.StartupError == readOnlyTemp,
	}
}

// SaveComparison only pairs reports produced by the same demo protocol.
// A real second failure is still a measurement. Missing evidence is not.
func SaveComparison(single, revised Report) (string, error) {
	if !runID.MatchString(single.RunID) || !runID.MatchString(revised.RunID) || single.RunID == revised.RunID ||
		!single.SingleAttempt || single.Feedback != nil || len(single.Scenarios) != 2 ||
		revised.SingleAttempt || revised.Feedback == nil || len(revised.Scenarios) != 3 ||
		*revised.Feedback != (Feedback{Trigger: string(proposal.ReadOnlyTmp), Revisions: 1}) {
		return "", errors.New("expected separate single-attempt and revised demo runs")
	}
	if single.Cleanup != Verified || revised.Cleanup != Verified || single.Failure != "" || revised.Failure != "" ||
		single.Checks == "" || single.Checks != revised.Checks ||
		!reflect.DeepEqual(single.Scenarios, revised.Scenarios[:2]) {
		return "", errors.New("cleanup, criteria or initial observations do not match")
	}
	if err := verifyDemo(revised); err != nil {
		return "", err
	}
	base, a := revised.Scenarios[0], revised.Scenarios[1]

	result := struct {
		Baseline string  `json:"baseline_digest"`
		First    string  `json:"first_candidate_digest"`
		Image    string  `json:"image_digest"`
		Single   outcome `json:"single_attempt"`
		Revised  outcome `json:"with_feedback"`
	}{base.Manifest, a.Manifest, base.Image, summarize(single), summarize(revised)}
	data, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		return "", err
	}
	md := "# KubeVerdict · Local feedback comparison\n\n" +
		"The two Kind runs used matching baseline and initial patch manifests, runtime images and checks. Both cleanups were verified.\n\n" +
		"| Strategy | Patch attempts | First verdict | Final verdict | Evidence |\n|---|---|---|---|---|\n"
	for _, row := range []struct {
		label string
		outcome
	}{{"Single attempt", result.Single}, {"Local feedback", result.Revised}} {
		md += fmt.Sprintf("| %s | %d | %s | %s | [%s](../%s/report.md) |\n", row.label, row.Attempts, row.First, row.Final, row.RunID, row.RunID)
	}
	md += "\nThe baseline is excluded from attempt counts. Both first attempts failed on read-only /tmp. Only the feedback run tested the writable /tmp revision. These results cover one synthetic workload and one pair of runs.\n"
	return publish("comparison-"+single.RunID, "comparison.json", data, md)
}

// A is the negative control. B may have a measured failure of its own.
func verifyDemo(r Report) error {
	if len(r.Scenarios) != 3 {
		return errors.New("expected three demo scenarios")
	}
	base, a, b := r.Scenarios[0], r.Scenarios[1], r.Scenarios[2]
	if base.Name != "baseline" || a.Name != "candidate-a" || b.Name != "candidate-b" ||
		!base.PolicyVerified() || !a.PolicyVerified() || !b.PolicyVerified() ||
		base.Manifest == a.Manifest || b.Manifest == a.Manifest || b.Manifest == base.Manifest ||
		base.Verdict != "" || base.StartupError != "" || a.Verdict != validation.Fail || a.StartupError != readOnlyTemp {
		return errors.New("missing or inconsistent demo measurements")
	}

	for _, candidate := range r.Scenarios[1:] {
		decision := validation.Evaluate(validation.Evidence{
			EnvironmentVerified: true, CandidateApplied: true,
			Baseline: measured(base), Candidate: measured(candidate),
		})
		if decision.Verdict == validation.Inconclusive || decision.Verdict != candidate.Verdict {
			return errors.New("verdict is unsupported by the recorded measurements")
		}
	}
	return nil
}
