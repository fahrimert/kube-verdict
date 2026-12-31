package main

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReview(t *testing.T) {
	const sandbox = `set -eu
[[ "$4" == "$(git rev-parse HEAD)" ]]
cat "$3.jsonl"
if [[ "$3" == resources && "$EDIT" == yes ]]; then
    echo changed >> deploy/demo/baseline.yaml
fi
printf '{"cleaned":"%s"}\n' "$2"
`
	for _, tc := range []string{"pass", "failed recovery", "missing recovery", "source changed mid-run"} {
		t.Run(tc, func(t *testing.T) {
			t.Chdir(t.TempDir())
			t.Setenv("EDIT", "no")
			if tc == "source changed mid-run" {
				t.Setenv("EDIT", "yes")
			}
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-c", "user.name=Demo", "-c", "user.email=demo@example.invalid", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
				data, err := cmd.CombinedOutput()
				if err != nil {
					t.Fatalf("git: %v %s", err, data)
				}
				return strings.TrimSpace(string(data))
			}
			write := func(path string, data []byte) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			first, second := observations(), recoveryRecords(2000, 3000)
			first[0].Load, first[2].Load = usageLoad(200, 7000), usageLoad(200, 8000)
			if tc == "failed recovery" {
				second[2].Recovery.ElapsedMS = 9000
			}
			if tc == "missing recovery" {
				second[2].Recovery = nil
			}
			git("init", "-q")
			write(".gitignore", []byte("/reports/\n"))
			write("test/sandbox/run.sh", []byte(sandbox))
			write("resources.jsonl", encode(t, first))
			write("recovery.jsonl", encode(t, second))
			write("deploy/demo/baseline.yaml", []byte("readOnlyRootFilesystem: false\n"))
			write("deploy/demo/candidate-a.yaml", []byte("readOnlyRootFilesystem: true\n"))
			write("deploy/demo/candidate-b.yaml", []byte("readOnlyRootFilesystem: true\nmountPath: /tmp\n"))
			git("add", ".")
			git("commit", "-qm", "demo")
			var out bytes.Buffer
			err := reviewDemo(t.Context(), "", &out)
			if (err == nil) != (tc == "pass") {
				t.Fatalf("unexpected result: %v %s", err, out.String())
			}
			dirs, err := filepath.Glob("reports/full-*")
			if err != nil {
				t.Fatal(err)
			}
			if tc == "source changed mid-run" {
				if len(dirs) != 0 {
					t.Fatal("published stale review")
				}
				return
			}
			if len(dirs) != 1 {
				t.Fatal(dirs)
			}
			id := strings.TrimPrefix(dirs[0], "reports/full-")
			check := func() error { return reviewDemo(t.Context(), id, io.Discard) }
			path := dirs[0] + "/report.md"
			md, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc != "pass" {
				if check() == nil || bytes.Contains(md, []byte("Review draft")) {
					t.Fatal("review despite unsuccessful run")
				}
				return
			}
			if err := check(); err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"Review draft", git("rev-parse", "HEAD"), "+mountPath: /tmp", "| 2000 | 3000 | 7000 |", "check-review RUN=" + id} {
				if !bytes.Contains(md, []byte(want)) {
					t.Fatalf("missing %q", want)
				}
			}
			if reviewDemo(t.Context(), "../"+id, io.Discard) == nil {
				t.Fatal("accepted path instead of ID")
			}
			for _, file := range []string{path, dirs[0] + "/verdict.json", "reports/" + id + "/evidence.json", "reports/" + id + "/report.md", "deploy/demo/candidate-b.yaml"} {
				before, err := os.ReadFile(file)
				if err != nil {
					t.Fatal(err)
				}
				write(file, append(before, ' '))
				if check() == nil {
					t.Fatalf("accepted changed %s", file)
				}
				write(file, before)
			}
			if err := check(); err != nil {
				t.Fatal(err)
			}
			// A valid JSON edit to a field absent from Markdown must also invalidate the draft.
			evidenceFile := "reports/" + id + "/evidence.json"
			original, err := os.ReadFile(evidenceFile)
			if err != nil {
				t.Fatal(err)
			}
			changed := bytes.Replace(original, []byte(`"min_gap_us": 20000`), []byte(`"min_gap_us": 20001`), 1)
			write(evidenceFile, changed)
			if check() == nil {
				t.Fatal("accepted changed measurement")
			}
			write(evidenceFile, original)
			git("commit", "--allow-empty", "-qm", "new commit")
			if check() == nil {
				t.Fatal("accepted stale commit")
			}
		})
	}
}
