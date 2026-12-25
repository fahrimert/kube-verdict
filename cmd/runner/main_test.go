package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func TestRunnerExit(t *testing.T) {
	// Simulate sandbox output and the cleanup trap without Docker.
	const script = `cat observations.jsonl
case "$MODE" in
  cleanup-failed) exit 1 ;;
  silent) exit 0 ;;
  wrong-id) printf '{"cleaned":"other"}\n'; exit 0 ;;
esac
printf '{"cleaned":"%s"}\n' "$2"
case "$MODE" in
  sandbox-failed) exit 1 ;;
  allowlist) exit 41 ;;
  scanner) exit 42 ;;
esac
`
	for _, tc := range []struct {
		name, mode                      string
		bothPass, expectDemo, wantError bool
	}{
		{"failed cleanup", "cleanup-failed", false, false, true},
		{"missing acknowledgement", "silent", false, false, true},
		{"different cluster", "wrong-id", false, false, true},
		{"failed experiment with verified cleanup", "sandbox-failed", false, false, true},
		{"unexpected Deployment changes", "allowlist", false, false, true},
		{"scanner failed", "scanner", false, false, true},
		{"report path blocked", "blocked", false, false, true},
		{"normal comparison", "", false, false, false},
		{"both passed", "", true, false, false},
		{"demo regression", "", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.MkdirAll("test/sandbox", 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile("test/sandbox/run.sh", []byte(script), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("MODE", tc.mode)
			if tc.mode == "blocked" {
				if err := os.WriteFile("reports", nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			r := observations()
			if tc.bothPass {
				r[1] = r[2]
				r[1].UID, r[1].Scenario = "a", "candidate-a"
			}
			if err := os.WriteFile("observations.jsonl", encode(t, r), 0600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err := runExperiment("kv-111111111111", options{expectDemo: tc.expectDemo}, &out)
			if (err != nil) != tc.wantError {
				t.Fatalf("unexpected result: %v, %q", err, out.String())
			}
			if tc.mode != "" && (!strings.Contains(err.Error(), "INCONCLUSIVE") || strings.Contains(out.String(), ": PASS")) {
				t.Fatalf("published results despite failure: %v %q", err, out.String())
			}
			if tc.mode == "blocked" {
				return
			}
			files, err := filepath.Glob("reports/*/evidence.json")
			if err != nil || len(files) != 1 || !strings.Contains(out.String(), files[0]) {
				t.Fatalf("expected one saved report: %v, %q", files, out.String())
			}
			data, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			var report evidence.Report
			if err := json.Unmarshal(data, &report); err != nil {
				t.Fatal(err)
			}
			if report.Finished.Before(report.Started) || report.Started.IsZero() || report.Scenarios[0].Readiness != validation.Passed {
				t.Fatalf("missing timing or baseline: %+v", report)
			}
			if tc.mode != "" {
				wantCleanup := evidence.Unverified
				if tc.mode == "allowlist" && !strings.Contains(report.Failure, "allowlist") ||
					tc.mode == "scanner" && !strings.Contains(report.Failure, "Kyverno") {
					t.Fatalf("lost policy failure: %q", report.Failure)
				}
				if tc.mode == "sandbox-failed" || tc.mode == "allowlist" || tc.mode == "scanner" {
					wantCleanup = evidence.Verified
				}
				if report.Cleanup != wantCleanup || report.Failure == "" || report.Scenarios[1].Verdict != validation.Inconclusive || report.Scenarios[2].Verdict != validation.Inconclusive {
					t.Fatalf("unsafe report: %+v", report)
				}
			} else if report.Cleanup != evidence.Verified || report.Scenarios[2].Verdict != validation.Pass || !strings.Contains(out.String(), "candidate-b: PASS") {
				t.Fatalf("missing decision: %q", out.String())
			}
		})
	}
}
