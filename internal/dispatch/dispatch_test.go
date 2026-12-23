package dispatch

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

const uid = "11111111-2222-3333-4444-555555555555"

func saveDemo(id string) error {
	r := evidence.New(id, time.Now())
	r.Finished = time.Now().UTC()
	r.Cleanup = evidence.Verified
	r.Scenarios[0].Name = "baseline"
	r.Scenarios[1] = evidence.Scenario{Name: "candidate-a", Verdict: validation.Fail}
	r.Scenarios[2] = evidence.Scenario{Name: "candidate-b", Verdict: validation.Pass}
	_, err := r.Save()
	return err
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
