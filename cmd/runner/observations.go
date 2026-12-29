package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strings"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"github.com/fahrimert/kube-verdict/internal/load"
	"github.com/fahrimert/kube-verdict/internal/validation"
	kjson "sigs.k8s.io/json"
)

// The sandbox emits one record after checking each live Pod against its
// manifest. Pointers distinguish a missing measurement from false or zero.
type record struct {
	Recovery        *recoveryRecord    `json:"recovery,omitempty"`
	Load            *load.Samples      `json:"load,omitempty"`
	Kyverno         kyverno.Assessment `json:"kyverno"`
	ManifestAllowed bool               `json:"manifestAllowed"`
	Manifest        string             `json:"manifest"`
	Scenario        string             `json:"scenario"`
	UID             string             `json:"uid"`
	Image           string             `json:"image"`
	ReadOnly        *bool              `json:"readOnly"`
	Ready           *bool              `json:"ready"`
	ExitCode        *int               `json:"exitCode"`
	Logs            string             `json:"logs"`
	CheckStatus     *int               `json:"checkStatus"`
	Checks          string             `json:"checks"`
}

type recoveryRecord struct {
	Original    string `json:"original"`
	Replacement string `json:"replacement"`
	Image       string `json:"image"`
	Checks      string `json:"checks"`
	ElapsedMS   int64  `json:"elapsedMS"`
}

// The sandbox verifies ownership and readiness before emitting the record.
// Cross-check identity against every original Pod and the other replacement.
func recoveryMS(records []record, i int) int64 {
	r := records[i]
	p := r.Recovery
	if p == nil || p.Original != r.UID || p.Replacement == "" || p.Image != r.Image || p.Checks != checkOK {
		return 0
	}
	for j, other := range records {
		if other.UID == p.Replacement || (j != i && other.Recovery != nil && other.Recovery.Replacement == p.Replacement) {
			return 0
		}
	}
	return p.ElapsedMS
}

const (
	timestamp = `[0-9]{4}/[0-9]{2}/[0-9]{2} [0-9]{2}:[0-9]{2}:[0-9]{2} `
	checkOK   = "/healthz 200 ok\n/readyz 200 ok\n/smoke 200 ok"
)

var (
	readOnlyFailure = regexp.MustCompile(`^` + timestamp + `Demo startup failed: temporary storage check failed: create temporary file: open /tmp/kube-verdict-[0-9]+: read-only file system\n?$`)
	httpFailure     = regexp.MustCompile(`^(/healthz 200 ok\n)?(/readyz 200 ok\n)?` + timestamp + `/(healthz|readyz|smoke): unexpected response \(HTTP [1-5][0-9]{2}\)(\ncommand terminated with exit code 1)?$`)
)

func (r record) observation() validation.Observation {
	// containerd may report either a digest or a registry reference with @digest.
	o := validation.Observation{ImageDigest: r.Image[strings.LastIndexByte(r.Image, '@')+1:]}
	if r.ReadOnly != nil {
		o.Policy = validation.Failed
		if *r.ReadOnly {
			o.Policy = validation.Passed
		}
	}
	if r.Ready != nil {
		o.Readiness = validation.Failed
		if *r.Ready {
			o.Readiness = validation.Passed
		}
	}
	if r.ExitCode != nil {
		o.StartupExitCode = r.ExitCode
		o.ReadOnlyTempError = readOnlyFailure.MatchString(r.Logs)
		if r.CheckStatus == nil && r.Checks == "" {
			o.Smoke = validation.NotRun
		}
	} else if r.CheckStatus != nil && r.Logs == "" {
		switch {
		case *r.CheckStatus == 0 && r.Checks == checkOK:
			o.Smoke = validation.Passed
		case *r.CheckStatus == 1 && httpFailure.MatchString(r.Checks):
			o.Smoke = validation.Failed
		}
	}
	return o
}

var scenarios = [...]string{"baseline", "candidate-a", "candidate-b"}

// Preserve the valid prefix for diagnostics if the sandbox stopped early.
func readObservations(data []byte, records []record) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	seen := make(map[string]bool)
	for i := range records {
		var raw json.RawMessage
		var r record
		if err := decoder.Decode(&raw); err != nil {
			return fmt.Errorf("missing observation for %s", scenarios[i])
		}
		if strict, err := kjson.UnmarshalStrict(raw, &r); err != nil || len(strict) != 0 {
			return fmt.Errorf("malformed observation for %s", scenarios[i])
		}
		if r.Scenario != scenarios[i] || r.UID == "" || seen[r.UID] {
			return fmt.Errorf("unexpected scenario or Pod identity for %s", scenarios[i])
		}
		seen[r.UID] = true
		records[i] = r
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("unexpected extra sandbox output")
	}
	return nil
}

func (r record) scenario(name string) evidence.Scenario {
	s := evidence.Observed(name, r.Manifest, r.observation())
	if r.ManifestAllowed {
		s.ManifestAllowed = validation.Passed
	}
	expected := "pass"
	if name == "baseline" {
		expected = "fail"
	}
	if s.Manifest != evidence.Unknown && r.Kyverno == kyverno.Expected(s.Manifest, expected) {
		s.Kyverno = &r.Kyverno
	}
	return s
}

func compare(base, candidate record) validation.Decision {
	if !base.scenario("baseline").PolicyVerified() || !candidate.scenario(candidate.Scenario).PolicyVerified() ||
		candidate.Manifest == base.Manifest {
		return validation.Decision{Verdict: validation.Inconclusive, Reason: "Missing or inconsistent manifest, Kyverno or live policy evidence."}
	}
	return validation.Evaluate(validation.Evidence{
		EnvironmentVerified: true, // The sandbox checks isolation before emitting observations.
		CandidateApplied:    true,
		Baseline:            base.observation(),
		Candidate:           candidate.observation(),
	})
}

func evaluateRun(report *evidence.Report, data []byte, sandboxErr error) {
	// A failed experiment can still have a successful teardown. Require an
	// explicit final acknowledgement for this particular cluster.
	marker := []byte(fmt.Sprintf("{\"cleaned\":\"%s\"}\n", report.RunID))
	data, cleaned := bytes.CutSuffix(data, marker)
	if cleaned {
		report.Cleanup = evidence.Verified
	}
	var records [3]record
	var exit *exec.ExitError
	stopped := report.Feedback != nil && report.Feedback.Revisions == 0 &&
		errors.As(sandboxErr, &exit) && exit.ExitCode() == 43
	count := len(records)
	if stopped || report.SingleAttempt {
		count = 2
	}
	err := readObservations(data, records[:count])
	size := len(scenarios)
	if report.SingleAttempt {
		size = 2
	}
	report.Scenarios = make([]evidence.Scenario, size)
	for i := range report.Scenarios {
		report.Scenarios[i] = records[i].scenario(scenarios[i])
	}
	switch {
	case !cleaned:
		report.Failure = "Sandbox cleanup could not be verified."
	case records[1].Load != nil || (report.Load == nil && (records[0].Load != nil || records[2].Load != nil)):
		report.Failure = "Unexpected load measurements."
	case report.Resources == nil && ((records[0].Load != nil && records[0].Load.Resources != nil) ||
		(records[2].Load != nil && records[2].Load.Resources != nil)):
		report.Failure = "Unexpected resource measurements."
	case records[1].Recovery != nil || (report.Recovery == nil && (records[0].Recovery != nil || records[2].Recovery != nil)):
		report.Failure = "Unexpected Pod recovery measurements."
	case errors.Is(sandboxErr, context.Canceled):
		report.Failure = "Experiment cancelled before completion."
	case errors.Is(sandboxErr, context.DeadlineExceeded):
		report.Failure = "Experiment exceeded its time limit."
	case errors.As(sandboxErr, &exit) && exit.ExitCode() == 41:
		report.Failure = "Deployment changes were outside the demo allowlist."
	case errors.As(sandboxErr, &exit) && exit.ExitCode() == 42:
		report.Failure = "Kyverno could not confirm the expected policy result for the Deployment."
	case report.Load != nil && errors.As(sandboxErr, &exit) && exit.ExitCode() == 44:
		report.Failure = "The local HTTP load probe did not complete successfully."
	case report.Recovery != nil && errors.As(sandboxErr, &exit) && exit.ExitCode() == 45:
		report.Failure = "Pod ownership or recovery could not be verified within the observation window."
	case sandboxErr != nil && records[0].Scenario == "":
		report.Failure = "Sandbox failed before a baseline could be verified."
	case sandboxErr != nil && records[1].Scenario == "" && (report.Scenarios[0].Readiness != validation.Passed || report.Scenarios[0].HTTP != validation.Passed):
		report.Failure = "Baseline health was not confirmed. Candidates were skipped."
	case err != nil:
		report.Failure = err.Error()
	case stopped:
		// The runner closed the reply channel without requesting a revision.
	case report.Feedback != nil && (report.Feedback.Rejected || report.Feedback.Revisions != 1):
		report.Failure = "The sandbox ran without an authorized revision."
	case sandboxErr != nil:
		report.Failure = "The sandbox did not complete successfully."
	}
	for i := 1; i < len(report.Scenarios); i++ {
		s := &report.Scenarios[i]
		if report.Failure != "" {
			s.Verdict, s.Reason = validation.Inconclusive, report.Failure
			continue
		}
		if i >= count {
			s.Verdict, s.Reason = validation.Inconclusive, "No revision was requested. Candidate B was skipped."
			if report.Feedback.Rejected {
				s.Reason = "Revision rejected before submission. Candidate B was skipped."
			}
			continue
		}
		d := compare(records[0], records[i])
		s.Verdict, s.Reason = d.Verdict, d.Reason
	}
	if report.Load != nil {
		report.CompareLoad(records[0].Load, records[2].Load)
	}
	if report.Resources != nil {
		report.CompareResources(records[0].Load, records[2].Load)
	}
	if report.Recovery != nil {
		report.CompareRecovery(recoveryMS(records[:], 0), recoveryMS(records[:], 2))
	}
}
