package evidence

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func TestReportFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	r := New("kv-012345abcdef", time.Now())
	r.Finished = time.Now().UTC()
	r.Cleanup = Verified
	hash := "sha256:" + strings.Repeat("b", 64)
	exit := 1
	o := validation.Observation{ImageDigest: hash, Policy: validation.Failed, Readiness: validation.Passed, Smoke: validation.Passed}
	r.Scenarios[0] = Observed("baseline", hash, o)
	o.Policy = validation.Passed
	r.Scenarios[2] = Observed("candidate-b", hash, o)
	r.Scenarios[2].Verdict, r.Scenarios[2].Reason = validation.Pass, "All checks passed."
	o.StartupExitCode, o.ReadOnlyTempError = &exit, true
	o.Smoke, o.Readiness = validation.NotRun, validation.Failed
	r.Scenarios[1] = Observed("candidate-a", hash, o)
	r.Scenarios[1].Verdict, r.Scenarios[1].Reason = validation.Fail, "Startup failed."

	for i := range r.Scenarios {
		result := "pass"
		if i == 0 {
			result = "fail"
		}
		a := kyverno.Expected(hash, result)
		r.Scenarios[i].Kyverno = &a
		r.Scenarios[i].ManifestAllowed = validation.Passed
	}
	dir, err := r.Save()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "evidence.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved Report
	if err := json.Unmarshal(data, &saved); err != nil || !reflect.DeepEqual(r, saved) {
		t.Fatalf("JSON mismatch: %v, %+v", err, saved)
	}
	md, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, fragment := range []string{r.RunID, hash, r.Checks, "Cleanup **VERIFIED**", "Startup exit 1", "16 MiB", "Resilience **NOT_RUN**", "Cost **NOT_RUN**",
		"| candidate-a | PASSED | pass | PASSED | FAILED | NOT_RUN | **FAIL** |", "| candidate-b | PASSED | pass | PASSED | PASSED | PASSED | **PASS** |", saved.Scenarios[1].Reason, saved.Scenarios[2].Reason} {
		if !strings.Contains(string(md), fragment) {
			t.Errorf("Markdown missing %q", fragment)
		}
	}
	for _, name := range []string{"", "report.md", "evidence.json"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm()&0077 != 0 {
			t.Errorf("expected private path for %q", name)
		}
	}
	r.Failure = "Another run"
	if _, err := r.Save(); err == nil {
		t.Fatal("overwrote a previous run")
	}
	entries, err := os.ReadDir("reports")
	if err != nil || len(entries) != 1 || entries[0].Name() != r.RunID {
		t.Fatalf("unexpected report directories: %v", entries)
	}
}

func TestUnknownEvidence(t *testing.T) {
	t.Chdir(t.TempDir())
	r := New("../escape", time.Now())
	if _, err := r.Save(); err == nil {
		t.Fatal("accepted unsafe run ID")
	}
	exit := 2
	s := Observed("candidate-b", "secret", validation.Observation{ImageDigest: "secret", StartupExitCode: &exit})
	if s.Configuration != Unknown || s.Image != Unknown || s.Manifest != Unknown || s.Policy != Unknown || s.HTTP != Unknown || s.StartupError != Unknown {
		t.Errorf("unverified data in report: %+v", s)
	}
}
