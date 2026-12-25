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
	"github.com/fahrimert/kube-verdict/internal/validation"
)

// The sandbox emits one record after checking each live Pod against its
// manifest. Pointers distinguish a missing measurement from false or zero.
type record struct {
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
func readObservations(data []byte) ([3]record, error) {
	var records [3]record
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	seen := make(map[string]bool)
	for i, name := range scenarios {
		var r record
		if err := decoder.Decode(&r); err != nil {
			return records, fmt.Errorf("missing or malformed observation for %s", name)
		}
		if r.Scenario != name || r.UID == "" || seen[r.UID] {
			return records, fmt.Errorf("unexpected scenario or Pod identity for %s", name)
		}
		seen[r.UID] = true
		records[i] = r
	}
	if decoder.Decode(new(any)) != io.EOF {
		return records, errors.New("unexpected extra sandbox output")
	}
	return records, nil
}

func evaluateRun(report *evidence.Report, data []byte, sandboxErr error) {
	// A failed experiment can still have a successful teardown. Require an
	// explicit final acknowledgement for this particular cluster.
	marker := []byte(fmt.Sprintf("{\"cleaned\":\"%s\"}\n", report.RunID))
	data, cleaned := bytes.CutSuffix(data, marker)
	if cleaned {
		report.Cleanup = evidence.Verified
	}
	records, err := readObservations(data)
	var observations [3]validation.Observation
	for i, name := range scenarios {
		r := records[i]
		observations[i] = r.observation()
		s := evidence.Observed(name, r.Manifest, observations[i])
		if r.ManifestAllowed {
			s.ManifestAllowed = validation.Passed
		}
		expected := "pass"
		if i == 0 {
			expected = "fail"
		}
		if s.Manifest != evidence.Unknown && r.Kyverno == kyverno.Expected(s.Manifest, expected) {
			s.Kyverno = &r.Kyverno
		}
		report.Scenarios[i] = s
	}
	var exit *exec.ExitError
	switch {
	case !cleaned:
		report.Failure = "Sandbox cleanup could not be verified."
	case errors.Is(sandboxErr, context.Canceled):
		report.Failure = "Experiment cancelled before completion."
	case errors.Is(sandboxErr, context.DeadlineExceeded):
		report.Failure = "Experiment exceeded its time limit."
	case errors.As(sandboxErr, &exit) && exit.ExitCode() == 41:
		report.Failure = "Deployment changes were outside the demo allowlist."
	case errors.As(sandboxErr, &exit) && exit.ExitCode() == 42:
		report.Failure = "Kyverno could not confirm the expected policy result for the Deployment."
	case sandboxErr != nil && records[0].Scenario == "":
		report.Failure = "Sandbox failed before a baseline could be verified."
	case sandboxErr != nil && records[1].Scenario == "" && (observations[0].Readiness != validation.Passed || observations[0].Smoke != validation.Passed):
		report.Failure = "Baseline health was not confirmed. Candidates were skipped."
	case err != nil:
		report.Failure = err.Error()
	case sandboxErr != nil:
		report.Failure = "The sandbox did not complete successfully."
	}
	for i := 1; i < len(records); i++ {
		s := &report.Scenarios[i]
		if report.Failure != "" {
			s.Verdict, s.Reason = validation.Inconclusive, report.Failure
			continue
		}
		if !report.Scenarios[0].PolicyVerified() || !s.PolicyVerified() {
			s.Verdict, s.Reason = validation.Inconclusive, "Missing or inconsistent manifest, Kyverno or live policy evidence."
			continue
		}
		d := validation.Evaluate(validation.Evidence{
			EnvironmentVerified: true, // Run and cleanup checks succeeded.
			CandidateApplied:    true, // The sandbox rejects mismatched live Pods.
			Baseline:            observations[0],
			Candidate:           observations[i],
		})
		s.Verdict, s.Reason = d.Verdict, d.Reason
	}
}
