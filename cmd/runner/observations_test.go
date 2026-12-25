package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

const startupLog = "2026/12/22 19:24:35 Demo startup failed: temporary storage check failed: create temporary file: open /tmp/kube-verdict-4179121618: read-only file system\n"

func observations() []record {
	yes, no, zero, one := true, false, 0, 1
	image := "docker.io/library/import-2026-12-22@sha256:" + strings.Repeat("a", 64)
	r := []record{
		{Scenario: "baseline", UID: "base", Image: image, ReadOnly: &no, Ready: &yes, CheckStatus: &zero, Checks: checkOK},
		{Scenario: "candidate-a", UID: "a", Image: image, ReadOnly: &yes, Ready: &no, ExitCode: &one, Logs: startupLog},
		{Scenario: "candidate-b", UID: "b", Image: image, ReadOnly: &yes, Ready: &yes, CheckStatus: &zero, Checks: checkOK},
	}
	for i := range r {
		r[i].Manifest = "sha256:" + strings.Repeat(string("abc"[i]), 64)
		r[i].ManifestAllowed = true
		result := "pass"
		if i == 0 {
			result = "fail"
		}
		r[i].Kyverno = kyverno.Expected(r[i].Manifest, result)
	}
	return r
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
		{"missing scan", func(r []record) { r[2].Kyverno = kyverno.Assessment{} }, validation.Fail, validation.Inconclusive},
		{"substituted digest", func(r []record) { r[2].Kyverno = r[1].Kyverno }, validation.Fail, validation.Inconclusive},
		{"substituted target", func(r []record) { r[2].Kyverno.Target.Name = "other" }, validation.Fail, validation.Inconclusive},
		{"baseline passed", func(r []record) { r[0].Kyverno.Result = "pass" }, validation.Inconclusive, validation.Inconclusive},
		{"candidate failed", func(r []record) { r[2].Kyverno.Result = "fail" }, validation.Fail, validation.Inconclusive},
		{"live root writable", func(r []record) { r[2].ReadOnly = r[0].ReadOnly }, validation.Fail, validation.Inconclusive},
		{"unauthorized change", func(r []record) { r[2].ManifestAllowed = false }, validation.Fail, validation.Inconclusive},
		{"missing policy", func(r []record) { r[2].ReadOnly = nil }, validation.Fail, validation.Inconclusive},
		{"missing manifest", func(r []record) { r[2].Manifest = "" }, validation.Fail, validation.Inconclusive},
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
			report := evidence.Report{RunID: "kv-abcdef012345"}
			evaluateRun(&report, append(encode(t, r), cleaned...), nil)
			got := report.Scenarios
			if report.Failure != "" || got[1].Verdict != tc.a || got[2].Verdict != tc.b {
				t.Fatalf("got %+v, %v; want %s and %s", got, report.Failure, tc.a, tc.b)
			}
		})
	}
}

const cleaned = "{\"cleaned\":\"kv-abcdef012345\"}\n"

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
			report := evidence.Report{RunID: "kv-abcdef012345"}
			evaluateRun(&report, append(input, cleaned...), nil)
			if report.Failure == "" || report.Scenarios[1].Verdict != validation.Inconclusive || report.Scenarios[2].Verdict != validation.Inconclusive {
				t.Fatalf("accepted invalid observations: %+v", report)
			}
		})
	}
}

func TestPartialRun(t *testing.T) {
	r := observations()
	r[0].Ready = r[1].Ready
	r[0].Checks = "unexpected response"
	report := evidence.Report{RunID: "kv-abcdef012345"}
	evaluateRun(&report, append(encode(t, r[:1]), cleaned...), errors.New("sandbox failed"))
	if report.Cleanup != evidence.Verified || report.Failure == "" || report.Scenarios[0].Readiness != validation.Failed ||
		report.Scenarios[1].Policy != evidence.Unknown || report.Scenarios[2].Verdict != validation.Inconclusive {
		t.Fatalf("inaccurate partial report: %+v", report)
	}
}

func TestReportsOmitUntrustedOutput(t *testing.T) {
	t.Chdir(t.TempDir())
	const marker = "untrusted-private-value"
	r := observations()
	r[0].Image = marker + "@" + r[0].Image
	r[1].Logs = marker + startupLog
	r[1].Kyverno.Policy = marker
	r[2].Checks = marker
	report := evidence.New("kv-abcdef012345", time.Now())
	evaluateRun(&report, append(encode(t, r), cleaned...), errors.New(marker))
	dir, err := report.Save()
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"report.md", "evidence.json"} {
		data, err := os.ReadFile(filepath.Join(dir, file))
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte(marker)) || bytes.Contains(data, []byte("kube-verdict-4179121618")) {
			t.Errorf("raw output retained in %s", file)
		}
	}
}
