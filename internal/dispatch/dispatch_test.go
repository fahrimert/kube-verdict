package dispatch

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

const uid = "11111111-2222-3333-4444-555555555555"

func saveDemo(id string) error {
	r := demoReport(id)
	_, err := r.Save()
	return err
}

func demoReport(id string) evidence.Report {
	r := evidence.New(id, time.Now())
	r.Finished = time.Now().UTC()
	r.Cleanup = evidence.Verified
	r.Scenarios[0].Name = "baseline"
	r.Scenarios[1] = evidence.Scenario{Name: "candidate-a", Verdict: validation.Fail}
	r.Scenarios[2] = evidence.Scenario{Name: "candidate-b", Verdict: validation.Pass}
	for i := range r.Scenarios {
		s := &r.Scenarios[i]
		s.Manifest = "sha256:" + strings.Repeat(string("abc"[i]), 64)
		s.ManifestAllowed = validation.Passed
		result := "pass"
		s.Policy = validation.Passed
		if i == 0 {
			result = "fail"
			s.Policy = validation.Failed
		}
		a := kyverno.Expected(s.Manifest, result)
		s.Kyverno = &a
	}
	return r
}

func neverStart(t *testing.T) func(string) error {
	return func(id string) error {
		t.Errorf("unexpected second experiment %s", id)
		return errors.New("duplicate run")
	}
}

func TestDuplicateDuringAndAfterExecution(t *testing.T) {
	t.Chdir(t.TempDir())
	status, err := Once(uid, func(id string) error {
		// A concurrent observer gets a different file descriptor. Its
		// callback must not run while the first descriptor holds the lock.
		observer, err := Once(uid, neverStart(t))
		if err != nil || observer.Phase != Running || observer.UID != uid || observer.A != "" || observer.B != "" {
			t.Fatalf("observer: %+v, %v", observer, err)
		}
		return saveDemo(id)
	})
	if err != nil || status.Phase != Completed || status.A != validation.Fail || status.B != validation.Pass {
		t.Fatalf("initial result: %+v, %v", status, err)
	}
	recovered, err := Once(uid, neverStart(t))
	if err != nil || recovered != status {
		t.Fatalf("replay: %+v, %v", recovered, err)
	}
	replacement, err := Once("99999999-2222-3333-4444-555555555555", saveDemo)
	if err != nil || replacement.RunID == status.RunID {
		t.Fatalf("replacement request reused %s", status.RunID)
	}
}

func TestInterruptedOrFailedWorker(t *testing.T) {
	for _, saved := range []bool{false, true} {
		t.Chdir(t.TempDir())
		initial, err := Once(uid, func(id string) error {
			if saved {
				if err := saveDemo(id); err != nil {
					t.Fatal(err)
				}
			}
			return errors.New("worker stopped")
		})
		if err == nil || initial.Phase != Inconclusive {
			t.Fatalf("worker failure: %+v", initial)
		}
		replay, err := Once(uid, neverStart(t))
		if err == nil || replay != initial {
			t.Fatalf("unsafe recovery: %+v, %v", replay, err)
		}
	}
}

func TestWorkerProcessExit(t *testing.T) {
	// Exit without unwinding Once or writing evidence. This is a local
	// subprocess, with no Docker daemon or cluster involved.
	if os.Getenv("KV_TEST_EXIT_AFTER_CLAIM") == "1" {
		_, _ = Once(uid, func(string) error {
			os.Exit(72)
			return nil
		})
		t.Fatal("worker never started")
	}
	t.Chdir(t.TempDir())
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(binary, "-test.run=^TestWorkerProcessExit$")
	child.Env = append(os.Environ(), "KV_TEST_EXIT_AFTER_CLAIM=1")
	var exit *exec.ExitError
	if err := child.Run(); !errors.As(err, &exit) || exit.ExitCode() != 72 {
		t.Fatalf("worker did not exit at the claim boundary: %v", err)
	}
	got, err := Once(uid, neverStart(t))
	if err == nil || got.Phase != Inconclusive || !idPattern.MatchString(got.RunID) {
		t.Fatalf("interrupted run was not recognized: %+v, %v", got, err)
	}
}

func TestRejectChangedReport(t *testing.T) {
	t.Chdir(t.TempDir())
	initial, err := Once(uid, saveDemo)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("reports", initial.RunID, "evidence.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, changed := range [][]byte{
		bytes.Replace(data, []byte("FAIL"), []byte("PASS"), 1),
		bytes.Replace(data, []byte("VERIFIED"), []byte("UNVERIFIED"), 1),
		bytes.Replace(data, []byte(initial.RunID), []byte(NewID()), 1),
		[]byte("{"),
	} {
		if err := os.WriteFile(path, changed, 0600); err != nil {
			t.Fatal(err)
		}
		status, err := Once(uid, neverStart(t))
		if err == nil || status.Phase != Inconclusive || status.B != validation.Inconclusive {
			t.Fatalf("accepted changed evidence: %+v", status)
		}
	}
}

func TestInvalidIdentity(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, bad := range []string{"", "../invalid", uid + "/other", "not-a-uid"} {
		if _, err := Once(bad, neverStart(t)); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	dir := filepath.Join("reports", "requests", uid)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "run-id"), []byte("../other"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Once(uid, neverStart(t)); err == nil {
		t.Fatal("accepted invalid claim")
	}
}

func TestPartialJournalDoesNotRestart(t *testing.T) {
	t.Chdir(t.TempDir())
	dir := filepath.Join("reports", "requests", uid)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "evidence.sha256"), []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Once(uid, neverStart(t)); err == nil {
		t.Fatal("accepted incomplete journal")
	}
}

func TestRecoverOnlyReadsThePublishedClaim(t *testing.T) {
	t.Chdir(t.TempDir())
	id := NewID()
	if got, err := Recover(uid, id); err == nil || got.CleanupVerified {
		t.Fatalf("recovered missing claim: %+v, %v", got, err)
	}
	if _, err := os.Stat("reports"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("recovery created a journal: %v", err)
	}
	initial, err := Once(uid, func(id string) error {
		if got, err := Recover(uid, id); err != nil || got.Phase != Running || got.CleanupVerified {
			t.Fatalf("recovered active claim: %+v, %v", got, err)
		}
		return saveDemo(id)
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, wrong := range []string{"", "../bad", id} {
		if got, err := Recover(uid, wrong); err == nil || got.CleanupVerified || got.Phase == Completed {
			t.Fatalf("accepted mismatched claim: %+v, %v", got, err)
		}
	}
	if got, err := Recover(uid, initial.RunID); err != nil || got != initial || !got.CleanupVerified {
		t.Fatalf("lost completed result: %+v, %v", got, err)
	}
}

func TestRecoverCancelledExperiment(t *testing.T) {
	t.Chdir(t.TempDir())
	initial, err := Once(uid, func(id string) error {
		r := evidence.New(id, time.Now())
		r.Finished = time.Now().UTC()
		r.Cleanup = evidence.Verified
		r.Failure = "cancelled"
		r.Scenarios[1] = evidence.Scenario{Name: "candidate-a", Verdict: validation.Inconclusive}
		r.Scenarios[2] = evidence.Scenario{Name: "candidate-b", Verdict: validation.Inconclusive}
		if _, err := r.Save(); err != nil {
			t.Fatal(err)
		}
		return errors.New("worker stopped")
	})
	if err == nil || !initial.CleanupVerified || initial.Phase != Inconclusive {
		t.Fatalf("lost cleanup on interrupted run: %+v, %v", initial, err)
	}
	recovered, err := Recover(uid, initial.RunID)
	if err == nil || recovered != initial {
		t.Fatalf("cancelled replay: %+v, %v", recovered, err)
	}
	if got, err := Once(uid, neverStart(t)); err == nil || got != initial {
		t.Fatalf("inconsistent CLI replay: %+v, %v", got, err)
	}
	receipt := filepath.Join("reports", "requests", uid, "evidence.sha256")
	if err := os.WriteFile(receipt, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if got, err := Recover(uid, initial.RunID); err == nil || got.CleanupVerified || got.Phase != Inconclusive {
		t.Fatalf("accepted corrupted receipt: %+v, %v", got, err)
	}
}

func TestReplayRequiresKyvernoEvidence(t *testing.T) {
	t.Chdir(t.TempDir())
	got, err := Once(uid, func(id string) error {
		r := evidence.New(id, time.Now())
		r.Cleanup = evidence.Verified
		r.Scenarios[0].Name = "baseline"
		r.Scenarios[1] = evidence.Scenario{Name: "candidate-a", Verdict: validation.Fail}
		r.Scenarios[2] = evidence.Scenario{Name: "candidate-b", Verdict: validation.Pass}
		_, err := r.Save()
		return err
	})
	if err == nil || !got.CleanupVerified || got.Phase != Inconclusive {
		t.Fatalf("accepted a conclusive result without scans: %+v, %v", got, err)
	}
	replay, err := Recover(uid, got.RunID)
	if err == nil || replay != got {
		t.Fatalf("replayed decisions without policy evidence: %+v, %v", replay, err)
	}
}

func TestRejectSingleAttemptReceipt(t *testing.T) {
	t.Chdir(t.TempDir())
	status, err := Once(uid, func(id string) error {
		r := evidence.New(id, time.Now())
		r.Cleanup = evidence.Verified
		r.SingleAttempt = true
		r.Scenarios = r.Scenarios[:2]
		_, err := r.Save()
		return err
	})
	if err == nil || status.Phase != Inconclusive || status.CleanupVerified {
		t.Fatal("worker accepted a standalone single-attempt receipt")
	}
}

func TestRejectStandaloneExperiments(t *testing.T) {
	for name, edit := range map[string]func(*evidence.Report){
		"load":      func(r *evidence.Report) { r.Load = &evidence.LoadComparison{Verdict: validation.Fail} },
		"recovery":  func(r *evidence.Report) { r.Recovery = &evidence.RecoveryComparison{Verdict: validation.Pass} },
		"resources": func(r *evidence.Report) { r.Resources = &evidence.ResourceComparison{Verdict: validation.Pass} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			status, err := Once(uid, func(id string) error {
				r := demoReport(id)
				edit(&r)
				_, err := r.Save()
				return err
			})
			if err == nil || status.Phase != Inconclusive || status.CleanupVerified {
				t.Fatal("worker accepted a standalone experiment")
			}
		})
	}
}
