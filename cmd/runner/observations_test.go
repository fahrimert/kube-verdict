package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/validation"
)

const startupLog = "2026/12/22 19:24:35 Demo startup failed: temporary storage check failed: create temporary file: open /tmp/kube-verdict-4179121618: read-only file system\n"

func observations() []record {
	yes, no, zero, one := true, false, 0, 1
	image := "docker.io/library/import-2026-12-22@sha256:" + strings.Repeat("a", 64)
	return []record{
		{Scenario: "baseline", UID: "base", Image: image, ReadOnly: &no, Ready: &yes, CheckStatus: &zero, Checks: checkOK},
		{Scenario: "candidate-a", UID: "a", Image: image, ReadOnly: &yes, Ready: &no, ExitCode: &one, Logs: startupLog},
		{Scenario: "candidate-b", UID: "b", Image: image, ReadOnly: &yes, Ready: &yes, CheckStatus: &zero, Checks: checkOK},
	}
}

func encode(t *testing.T, records []record) []byte {
	t.Helper()
	var buf bytes.Buffer
	for _, r := range records {
		if err := json.NewEncoder(&buf).Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	return buf.Bytes()
}

func TestLiveEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func([]record)
		a, b   validation.Verdict
	}{
		{"demo", nil, validation.Fail, validation.Pass},
		{"outcomes follow evidence", func(r []record) {
			r[1], r[2] = r[2], r[1]
			r[1].Scenario, r[2].Scenario = "candidate-a", "candidate-b"
		}, validation.Pass, validation.Fail},
		{"unhealthy baseline", func(r []record) { r[0].Checks = "" }, validation.Inconclusive, validation.Inconclusive},
		{"unknown exit", func(r []record) { r[1].Logs = "read-only file system" }, validation.Inconclusive, validation.Pass},
		{"unrelated error log", func(r []record) { r[1].Logs = "untrusted: " + startupLog }, validation.Inconclusive, validation.Pass},
		{"image mismatch", func(r []record) { r[2].Image = "sha256:" + strings.Repeat("b", 64) }, validation.Fail, validation.Inconclusive},
		{"missing policy", func(r []record) { r[2].ReadOnly = nil }, validation.Fail, validation.Inconclusive},
		{"missing readiness", func(r []record) { r[2].Ready = nil }, validation.Fail, validation.Inconclusive},
		{"missing check status", func(r []record) { r[2].CheckStatus = nil }, validation.Fail, validation.Inconclusive},
		{"partial output", func(r []record) { r[2].Checks = "/healthz 200 ok" }, validation.Fail, validation.Inconclusive},
		{"kubectl failure", func(r []record) {
			one := 1
			r[2].CheckStatus, r[2].Checks = &one, "unable to upgrade connection"
		}, validation.Fail, validation.Inconclusive},
		{"HTTP failure", func(r []record) {
			one := 1
			r[2].CheckStatus = &one
			r[2].Checks = "/healthz 200 ok\n/readyz 200 ok\n2026/12/22 19:24:35 /smoke: unexpected response (HTTP 503)\ncommand terminated with exit code 1"
		}, validation.Fail, validation.Fail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := observations()
			if tc.change != nil {
				tc.change(r)
			}
			got, err := evaluateRun(encode(t, r))
			if err != nil || got[0].decision.Verdict != tc.a || got[1].decision.Verdict != tc.b {
				t.Fatalf("got %+v, %v; want %s and %s", got, err, tc.a, tc.b)
			}
		})
	}
}

func TestRejectInvalidRun(t *testing.T) {
	r := observations()
	records := encode(t, r)
	for name, input := range map[string][]byte{
		"incomplete":        encode(t, r[:2]),
		"unexpected output": append(bytes.Clone(records), "trailing data"...),
		"extra record":      append(bytes.Clone(records), records...),
		"wrong order":       encode(t, []record{r[0], r[2], r[1]}),
		"reused pod":        bytes.Replace(records, []byte(`"uid":"b"`), []byte(`"uid":"a"`), 1),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := evaluateRun(input); err == nil {
				t.Fatal("accepted invalid observations")
			}
		})
	}
}
