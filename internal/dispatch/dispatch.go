// Package dispatch binds a Kubernetes request UID to one local experiment.
// The journal belongs to one trusted Linux worker host, not to the controller.
package dispatch

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"syscall"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

const (
	Running      = "Running"
	Completed    = "Completed"
	Inconclusive = "Inconclusive"
)

var (
	uidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	idPattern  = regexp.MustCompile(`^kv-[0-9a-f]{12}$`)
)

type Status struct {
	UID             string             `json:"uid"`
	RunID           string             `json:"run_id,omitempty"`
	Phase           string             `json:"phase"`
	A               validation.Verdict `json:"candidate_a,omitempty"`
	B               validation.Verdict `json:"candidate_b,omitempty"`
	CleanupVerified bool               `json:"cleanup_verified,omitempty"`
}

func NewID() string {
	var id [6]byte
	rand.Read(id[:])
	return fmt.Sprintf("kv-%x", id)
}

// Once allows a restarted coordinator to observe an active run or recover its
// published result. A lost worker without a report must never trigger a retry.
func Once(uid string, execute func(string) error) (Status, error) {
	return dispatch(uid, "", execute)
}

// Recover inspects a claim that was already published to Kubernetes. It never
// allocates another ID, even if the local journal has disappeared.
func Recover(uid, id string) (Status, error) {
	if !idPattern.MatchString(id) {
		return Status{}, errors.New("invalid expected experiment ID")
	}
	return dispatch(uid, id, nil)
}

func dispatch(uid, expected string, execute func(string) error) (Status, error) {
	if !uidPattern.MatchString(uid) {
		return Status{}, errors.New("invalid request UID")
	}
	dir := filepath.Join("reports", "requests", uid)
	if execute != nil {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return Status{}, err
		}
	}
	lock, err := os.Open(dir)
	if err != nil {
		return Status{}, err
	}
	defer lock.Close()
	// A second caller should return promptly, even during a long Kind run.
	err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return Status{UID: uid, Phase: Running}, nil
	}
	if err != nil {
		return Status{}, err
	}

	claim := filepath.Join(dir, "run-id")
	data, err := os.ReadFile(claim)
	if execute == nil && (err != nil || string(data) != expected) {
		return Status{}, errors.New("missing or mismatched experiment claim")
	}
	newRun := errors.Is(err, os.ErrNotExist)
	var execErr error
	switch {
	case newRun:
		// A remaining receipt or an unexpected file means the journal
		// is damaged. Do not create a second sandbox for it.
		if entries, err := lock.ReadDir(-1); err != nil || len(entries) != 0 {
			return Status{}, errors.New("request directory has no trustworthy claim")
		}
		id := NewID()
		if _, err := os.Lstat(filepath.Join("reports", id)); !errors.Is(err, os.ErrNotExist) {
			return Status{}, errors.New("cannot reserve a fresh report directory")
		}
		// Record intent before any side effect. A partial write is never
		// interpreted as a new request.
		if err := writeOnce(claim, id); err != nil {
			return Status{}, err
		}
		data = []byte(id)
		execErr = execute(id)
	case err != nil:
		return Status{}, err
	case !idPattern.Match(data):
		return Status{}, errors.New("invalid experiment claim")
	}
	s, err := result(uid, string(data), filepath.Join(dir, "evidence.sha256"), newRun, execErr != nil)
	return s, errors.Join(execErr, err)
}

func writeOnce(path, value string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	return errors.Join(err, f.Sync(), f.Close())
}

func incomplete(uid, id string) Status {
	return Status{UID: uid, RunID: id, Phase: Inconclusive, A: validation.Inconclusive, B: validation.Inconclusive}
}

// Use the same atomically published evidence for the initial and replayed
// response. Only a small summary is allowed to leave the worker.
func result(uid, id, receipt string, newRun, failed bool) (Status, error) {
	s := incomplete(uid, id)
	data, err := os.ReadFile(filepath.Join("reports", id, "evidence.json"))
	if err != nil {
		return s, fmt.Errorf("missing evidence for %s, inspect the sandbox before retrying with a new UID: %w", id, err)
	}
	var report evidence.Report
	if err := json.Unmarshal(data, &report); err != nil || report.RunID != id || report.Cleanup != evidence.Verified {
		return s, errors.New("incomplete or mismatched experiment evidence")
	}
	if report.SingleAttempt || report.Load != nil || report.Recovery != nil || report.Resources != nil || len(report.Scenarios) != 3 {
		return s, errors.New("expected a complete two-candidate report")
	}
	a, b := report.Scenarios[1], report.Scenarios[2]
	if a.Name != "candidate-a" || b.Name != "candidate-b" {
		return s, errors.New("missing candidate evidence")
	}
	conclusive := report.Failure == "" && decided(a.Verdict) && decided(b.Verdict) &&
		report.Scenarios[0].Name == "baseline" && report.Scenarios[0].PolicyVerified() && a.PolicyVerified() && b.PolicyVerified()
	// A failed execution must never leave a replayable success receipt.
	if failed && conclusive {
		return s, errors.New("experiment failed despite conclusive evidence")
	}
	// Detect an edited or replaced report on replay. The journal and reports
	// share a trust boundary, so this is not a signature.
	sum := fmt.Sprintf("%x", sha256.Sum256(data))
	if newRun {
		if err := writeOnce(receipt, sum); err != nil {
			return s, err
		}
	} else if saved, err := os.ReadFile(receipt); err != nil || string(saved) != sum {
		return s, errors.New("missing receipt or changed evidence")
	}
	s.CleanupVerified = true
	if !conclusive {
		return s, errors.New("cleanup verified but comparison inconclusive")
	}
	s.Phase, s.A, s.B = Completed, a.Verdict, b.Verdict
	return s, nil
}

func decided(v validation.Verdict) bool {
	return v == validation.Pass || v == validation.Fail
}
