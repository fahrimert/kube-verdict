package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func TestFull(t *testing.T) {
	const sandbox = `set -eu
echo "$3" >> modes
cat "$3.jsonl"
if [[ "$3" == "$UNCLEAN" ]]; then exit 1; fi
if [[ "$3" == recovery && "$EDIT" == yes ]]; then
    echo changed >> reports/kv-*/evidence.json
fi
printf '{"cleaned":"%s"}\n' "$2"
`
	const pass, fail, unknown = validation.Pass, validation.Fail, validation.Inconclusive
	startupFailure := func(r []record) {
		r[2].Ready, r[2].ExitCode, r[2].Logs = r[1].Ready, r[1].ExitCode, startupLog
		r[2].CheckStatus, r[2].Checks = nil, ""
	}
	for _, tc := range []struct {
		name          string
		first, second func([]record)
		sandbox       func(*testing.T)
		want          validation.Verdict
		stop          bool
	}{
		{"all five checks", nil, nil, nil, pass, false},
		{"missing policy", func(r []record) { r[2].Kyverno = kyverno.Assessment{} }, nil, nil, unknown, true},
		{"broken B", startupFailure, nil, nil, fail, true},
		{"slow B", func(r []record) { r[2].Load.RoundsUS = fixedLoad(4000).RoundsUS }, nil, nil, fail, true},
		{"missing load", func(r []record) { r[0].Load = nil }, nil, nil, unknown, true},
		{"missing CPU", func(r []record) { r[2].Load.Resources = nil }, nil, nil, unknown, true},
		{"high RSS", func(r []record) { r[2].Load = usageLoad(200, 10000) }, nil, nil, fail, true},
		{"unverified first cleanup", nil, nil, func(t *testing.T) { t.Setenv("UNCLEAN", "resources") }, unknown, true},
		{"unverified second cleanup", nil, nil, func(t *testing.T) { t.Setenv("UNCLEAN", "recovery") }, unknown, false},
		{"changed first report", nil, nil, func(t *testing.T) { t.Setenv("EDIT", "yes") }, unknown, false},
		{"broken B during recovery", nil, startupFailure, nil, fail, false},
		{"slow recovery", nil, func(r []record) { r[2].Recovery.ElapsedMS = 8000 }, nil, fail, false},
		{"missing replacement", nil, func(r []record) { r[2].Recovery = nil }, nil, unknown, false},
		{"different manifest", nil, func(r []record) {
			r[2].Manifest = "sha256:" + strings.Repeat("d", 64)
			r[2].Kyverno = kyverno.Expected(r[2].Manifest, "pass")
		}, nil, unknown, false},
		{"different image", nil, func(r []record) {
			for i := range r {
				r[i].Image = "sha256:" + strings.Repeat("f", 64)
				if r[i].Recovery != nil {
					r[i].Recovery.Image = r[i].Image
				}
			}
		}, nil, unknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("UNCLEAN", "")
			t.Setenv("EDIT", "")
			if tc.sandbox != nil {
				tc.sandbox(t)
			}
			first, second := observations(), recoveryRecords(2000, 3000)
			first[0].Load, first[2].Load = usageLoad(200, 7000), usageLoad(200, 8000)
			if tc.first != nil {
				tc.first(first)
			}
			if tc.second != nil {
				tc.second(second)
			}
			if err := os.MkdirAll("test/sandbox", 0700); err != nil {
				t.Fatal(err)
			}
			for path, data := range map[string][]byte{
				"test/sandbox/run.sh": []byte(sandbox),
				"resources.jsonl":     encode(t, first),
				"recovery.jsonl":      encode(t, second),
			} {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			var out bytes.Buffer
			err := testFull(t.Context(), &out, nil)
			if (err != nil) != (tc.want != pass) || !strings.Contains(out.String(), "Final candidate-b: "+string(tc.want)) {
				t.Fatalf("unexpected outcome %v\n%s", err, out.String())
			}
			read := func(path string) []byte {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return data
			}
			dirs, err := filepath.Glob("reports/full-*")
			if err != nil || len(dirs) != 1 {
				t.Fatalf("unexpected directories %v: %v", dirs, err)
			}
			var v evidence.FullVerdict
			if err := json.Unmarshal(read(dirs[0]+"/verdict.json"), &v); err != nil {
				t.Fatal(err)
			}
			if v.Verdict != tc.want || v.Reason == "" || dirs[0] != "reports/full-"+v.ResourceRun {
				t.Fatalf("bad result %+v", v)
			}
			if tc.want == pass && (v.Policy != pass || v.Function != pass || v.Load != pass || v.Resources != pass || v.Recovery != pass || v.Manifest != first[2].Manifest) {
				t.Fatalf("missing checks %+v", v)
			}
			md := string(read(dirs[0] + "/report.md"))
			if !strings.Contains(md, "../"+v.ResourceRun+"/report.md") || !strings.Contains(md, v.Reason) {
				t.Fatal("missing first report or reason")
			}
			modes := string(read("modes"))
			if tc.stop {
				if modes != "resources\n" || v.RecoveryRun != "" || v.Recovery != "NOT_RUN" {
					t.Fatal("unexpected recovery")
				}
			} else if modes != "resources\nrecovery\n" || v.RecoveryRun == "" || v.ResourceRun == v.RecoveryRun || !strings.Contains(md, "../"+v.RecoveryRun+"/report.md") {
				t.Fatal("missing second run or link")
			}
		})
	}
}
