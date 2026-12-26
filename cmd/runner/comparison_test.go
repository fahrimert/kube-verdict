package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

// Exercise both modes and the real revision pipe without requiring Docker.
func TestCompareFeedback(t *testing.T) {
	const sandbox = `set -eu
echo "$3" >> modes
cat first.jsonl
if [[ $3 == feedback ]]; then
    IFS= read -r -t 2 suggestion
    [[ $suggestion == '` + revision + `' ]]
    cat revision.jsonl
fi
if [[ $3 == single && $STOP == yes ]]; then exit 1; fi
printf '{"cleaned":"%s"}\n' "$2"
`
	for _, tc := range []struct {
		name                 string
		stop, failedRevision bool
	}{
		{"matching evidence", false, false},
		{"failed revision remains visible", false, true},
		{"incomplete cleanup stops second run", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("STOP", "no")
			if tc.stop {
				t.Setenv("STOP", "yes")
			}
			r := observations()
			last := "PASS"
			if tc.failedRevision {
				last = "FAIL"
				r[2].Ready, r[2].ExitCode, r[2].Logs = r[1].Ready, r[1].ExitCode, startupLog
				r[2].CheckStatus, r[2].Checks = nil, ""
			}
			if err := os.MkdirAll("test/sandbox", 0700); err != nil {
				t.Fatal(err)
			}
			for path, data := range map[string][]byte{
				"test/sandbox/run.sh": []byte(sandbox),
				"first.jsonl":         encode(t, r[:2]),
				"revision.jsonl":      encode(t, r[2:]),
			} {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			err := compareFeedback(t.Context(), io.Discard)
			if (err != nil) != (tc.stop || tc.failedRevision) {
				t.Fatalf("unexpected comparison result: %v", err)
			}
			modes, err := os.ReadFile("modes")
			if err != nil {
				t.Fatal(err)
			}
			dirs, err := filepath.Glob("reports/comparison-*")
			if err != nil {
				t.Fatal(err)
			}
			if tc.stop {
				if string(modes) != "single\n" || len(dirs) != 0 {
					t.Fatal("continued after cleanup failure")
				}
				return
			}
			if string(modes) != "single\nfeedback\n" || len(dirs) != 1 {
				t.Fatal("unexpected comparison sequence")
			}
			load := func(path string) []byte {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			type result struct {
				ID       string `json:"run_id"`
				Attempts int    `json:"attempts"`
				First    string `json:"first_verdict"`
				Final    string `json:"final_verdict"`
			}
			var pair struct {
				Single  result `json:"single_attempt"`
				Revised result `json:"with_feedback"`
			}
			if err := json.Unmarshal(load(dirs[0]+"/comparison.json"), &pair); err != nil {
				t.Fatal(err)
			}
			if pair.Single.ID == pair.Revised.ID ||
				pair.Single != (result{pair.Single.ID, 1, "FAIL", "FAIL"}) ||
				pair.Revised != (result{pair.Revised.ID, 2, "FAIL", last}) {
				t.Fatalf("incorrect comparison: %+v", pair)
			}
			md := string(load(dirs[0] + "/report.md"))
			for _, id := range []string{pair.Single.ID, pair.Revised.ID} {
				if !strings.Contains(md, "../"+id+"/report.md") {
					t.Fatal("missing evidence link")
				}
			}
			for _, file := range []string{"report.md", "evidence.json"} {
				if bytes.Contains(load("reports/"+pair.Single.ID+"/"+file), []byte("candidate-b")) {
					t.Fatal("single run contains an unmeasured revision")
				}
			}
		})
	}
}

func TestRejectUnmatchedComparison(t *testing.T) {
	t.Chdir(t.TempDir())
	for name, edit := range map[string]func(*evidence.Report){
		"same run":                 func(r *evidence.Report) { r.RunID = "kv-111111111111" },
		"unverified cleanup":       func(r *evidence.Report) { r.Cleanup = evidence.Unverified },
		"different checks":         func(r *evidence.Report) { r.Checks += " changed" },
		"changed baseline":         func(r *evidence.Report) { r.Scenarios[0].HTTP = validation.Failed },
		"changed initial manifest": func(r *evidence.Report) { r.Scenarios[1].Manifest = "sha256:" + strings.Repeat("d", 64) },
		"changed image":            func(r *evidence.Report) { r.Scenarios[2].Image = "sha256:" + strings.Repeat("a", 63) + "b" },
		"missing B":                func(r *evidence.Report) { r.Scenarios = r.Scenarios[:2] },
		"no revision":              func(r *evidence.Report) { r.Feedback = nil },
		"extra revision":           func(r *evidence.Report) { r.Feedback.Revisions++ },
		"different trigger":        func(r *evidence.Report) { r.Feedback.Trigger = "UNKNOWN" },
		"rejected proposal":        func(r *evidence.Report) { r.Feedback.Rejected = true },
		"missing scan":             func(r *evidence.Report) { r.Scenarios[2].Kyverno = nil },
		"unknown result":           func(r *evidence.Report) { r.Scenarios[2].Verdict = validation.Inconclusive },
		"unsupported pass":         func(r *evidence.Report) { r.Scenarios[2].HTTP = validation.Failed },
	} {
		t.Run(name, func(t *testing.T) {
			s := evidence.New("kv-111111111111", time.Now())
			s.SingleAttempt = true
			r := evidence.New("kv-abcdef012345", time.Now())
			r.Feedback = &evidence.Feedback{Revisions: 1, Trigger: "READ_ONLY_TMP"}
			evaluateRun(&s, append(encode(t, observations()[:2]), `{"cleaned":"kv-111111111111"}`+"\n"...), nil)
			evaluateRun(&r, append(encode(t, observations()), cleaned...), nil)
			edit(&r)
			if dir, err := evidence.SaveComparison(s, r); err == nil || dir != "" {
				t.Fatal("accepted incompatible reports")
			}
		})
	}
}
