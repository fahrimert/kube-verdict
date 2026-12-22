package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/fahrimert/kube-verdict/internal/validation"
)

// The sandbox emits one record after checking each live Pod against its
// manifest. Pointers distinguish a missing measurement from false or zero.
type record struct {
	Scenario    string `json:"scenario"`
	UID         string `json:"uid"`
	Image       string `json:"image"`
	ReadOnly    *bool  `json:"readOnly"`
	Ready       *bool  `json:"ready"`
	ExitCode    *int   `json:"exitCode"`
	Logs        string `json:"logs"`
	CheckStatus *int   `json:"checkStatus"`
	Checks      string `json:"checks"`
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
	if r.ReadOnly == nil || r.Ready == nil {
		return o
	}
	o.Policy = validation.Failed
	if *r.ReadOnly {
		o.Policy = validation.Passed
	}
	o.Readiness = validation.Failed
	if *r.Ready {
		o.Readiness = validation.Passed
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

type result struct {
	scenario string
	decision validation.Decision
}

func evaluateRun(data []byte) ([2]result, error) {
	var results [2]result
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	seen := make(map[string]bool)
	var baseline validation.Observation
	for i, name := range []string{"baseline", "candidate-a", "candidate-b"} {
		var r record
		if err := decoder.Decode(&r); err != nil {
			return results, fmt.Errorf("missing or malformed observation for %s", name)
		}
		if r.Scenario != name || r.UID == "" || seen[r.UID] {
			return results, fmt.Errorf("unexpected scenario or Pod identity for %s", name)
		}
		seen[r.UID] = true
		if i == 0 {
			baseline = r.observation()
			continue
		}
		results[i-1] = result{name, validation.Evaluate(validation.Evidence{
			EnvironmentVerified: true, // Only called after successful isolation and cleanup.
			CandidateApplied:    true, // The sandbox rejects mismatched live Pods.
			Baseline:            baseline,
			Candidate:           r.observation(),
		})}
	}
	if decoder.Decode(new(any)) != io.EOF {
		return results, errors.New("unexpected extra sandbox output")
	}
	return results, nil
}
