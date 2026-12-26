package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func recoveryRecords(base, b int64) []record {
	r := observations()
	for i, ms := range map[int]int64{0: base, 2: b} {
		r[i].Recovery = &recoveryRecord{Original: r[i].UID, Replacement: r[i].UID + "-new", Image: r[i].Image, Checks: checkOK, ElapsedMS: ms}
	}
	return r
}

func TestRecoveryEvidence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		base, b int64
		change  func([]record)
		want    validation.Verdict
	}{
		{"relative limit", 2000, 7000, nil, validation.Pass},
		{"relative regression", 2000, 7010, nil, validation.Fail},
		{"absolute limit", 28000, 30000, nil, validation.Pass},
		{"absolute regression", 28000, 30010, nil, validation.Fail},
		{"slow reference", 30010, 100, nil, validation.Inconclusive},
		{"invalid clock", -10, 100, nil, validation.Inconclusive},
		{"unobserved", 100, 0, nil, validation.Inconclusive},
		{"past window", 100, 60010, nil, validation.Inconclusive},
		{"missing replacement", 100, 100, func(r []record) { r[2].Recovery = nil }, validation.Inconclusive},
		{"reused pod", 100, 100, func(r []record) { r[0].Recovery.Replacement = r[0].UID }, validation.Inconclusive},
		{"duplicate replacement", 100, 100, func(r []record) { r[2].Recovery.Replacement = r[0].Recovery.Replacement }, validation.Inconclusive},
		{"other original", 100, 100, func(r []record) { r[0].Recovery.Original = r[1].UID }, validation.Inconclusive},
		{"wrong image", 100, 100, func(r []record) { r[0].Recovery.Image = "different" }, validation.Inconclusive},
		{"unexpected recovery for A", 100, 100, func(r []record) { r[1].Recovery = r[0].Recovery }, validation.Inconclusive},
		{"partial HTTP", 100, 100, func(r []record) { r[2].Recovery.Checks = "/healthz 200 ok" }, validation.Inconclusive},
		{"bad policy", 100, 100, func(r []record) { r[2].ReadOnly = nil }, validation.Inconclusive},
		{"cleanup missing", 100, 100, nil, validation.Inconclusive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := recoveryRecords(tc.base, tc.b)
			if tc.change != nil {
				tc.change(r)
			}
			report := evidence.New("kv-abcdef012345", time.Now())
			report.Recovery = &evidence.RecoveryComparison{}
			data := encode(t, r)
			if tc.name != "cleanup missing" {
				data = append(data, cleaned...)
			}
			evaluateRun(&report, data, nil)
			resilience := map[validation.Verdict]validation.Check{validation.Pass: validation.Passed, validation.Fail: validation.Failed, validation.Inconclusive: evidence.Unknown}
			if report.Recovery.Verdict != tc.want || report.Recovery.Reason == "" || report.Resilience != resilience[tc.want] || report.Cost != validation.NotRun {
				t.Fatalf("unexpected recovery: %+v", report.Recovery)
			}
		})
	}
}

func TestRecoveryCommand(t *testing.T) {
	for _, ms := range []int64{3000, 8000, 0} {
		t.Chdir(t.TempDir())
		if err := os.MkdirAll("test/sandbox", 0700); err != nil {
			t.Fatal(err)
		}
		const script = `[[ $3 == recovery ]] || exit 1
cat records
printf '{"cleaned":"%s"}\n' "$2"
`
		if err := os.WriteFile("test/sandbox/run.sh", []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("records", encode(t, recoveryRecords(2000, ms)), 0600); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		report, err := experiment(t.Context(), "kv-abcdef012345", time.Minute, options{recovery: true}, &out)
		if (err != nil) != (ms != 3000) || report.Recovery == nil || report.Scenarios[2].Verdict != validation.Pass {
			t.Fatalf("unexpected command result: %s %v", out.String(), err)
		}
		dir := "reports/" + report.RunID
		data, err := os.ReadFile(dir + "/evidence.json")
		var saved evidence.Report
		if err != nil || json.Unmarshal(data, &saved) != nil || saved.Recovery == nil || *saved.Recovery != *report.Recovery || saved.Load != nil {
			t.Fatal("recovery summary missing")
		}
		md, err := os.ReadFile(dir + "/report.md")
		if err != nil || !strings.Contains(string(md), "Pod recovery · "+string(report.Recovery.Verdict)) || (ms != 0 && !strings.Contains(string(md), "7000 ms")) {
			t.Fatal("Markdown recovery summary missing")
		}
	}
}

func TestRecoveryIsolation(t *testing.T) {
	report := evidence.New("kv-abcdef012345", time.Now())
	evaluateRun(&report, append(encode(t, recoveryRecords(100, 100)), cleaned...), nil)
	if report.Failure == "" || report.Recovery != nil || report.Resilience != validation.NotRun || report.Scenarios[2].Verdict != validation.Inconclusive {
		t.Fatal("ordinary run accepted recovery measurements")
	}
}
