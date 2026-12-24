// Package controller maps worker observations to public ValidationRun status.
package controller

import (
	"context"
	"reflect"
	"regexp"
	"time"

	api "github.com/fahrimert/kube-verdict/api/v1alpha1"
	"github.com/fahrimert/kube-verdict/internal/control"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type Reconciler struct {
	client.Client
	Reader       client.Reader
	NamespaceUID string
}

var evidenceID = regexp.MustCompile(`^kv-[0-9a-f]{12}$`)

// Reconcile never waits for an experiment. The worker's status writes trigger
// another pass. Status().Update includes resourceVersion to fence stale writers.
func (r *Reconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if req.Namespace != control.Namespace {
		return ctrl.Result{}, nil
	}
	var run api.ValidationRun
	if err := r.Get(ctx, req.NamespacedName, &run); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if run.DeletionTimestamp != nil || run.Status.Phase == "Completed" || run.Status.Phase == "Inconclusive" {
		return ctrl.Result{}, nil
	}
	if err := control.VerifyNamespace(ctx, r.Reader, r.NamespaceUID); err != nil {
		return ctrl.Result{}, err
	}
	before := run.DeepCopy()
	delay := advance(&run, time.Now())
	if !reflect.DeepEqual(run.Status, before.Status) {
		if err := r.Status().Update(ctx, &run); err != nil {
			return ctrl.Result{}, client.IgnoreNotFound(err)
		}
	}
	return ctrl.Result{RequeueAfter: delay}, nil
}

func advance(run *api.ValidationRun, now time.Time) time.Duration {
	s := &run.Status
	w := s.Worker
	timeout, allowed := control.Timeout(run)
	s.ObservedGeneration = run.Generation
	// Leave the worker time to stop the sandbox and verify cleanup.
	deadline := run.CreationTimestamp.Add(timeout + 5*time.Minute)
	phase := "Pending"
	reason := ""
	switch {
	case !allowed:
		reason = "InvalidRequest"
	case w != nil && w.Stage == "Finished":
		if !w.CleanupVerified || !evidenceID.MatchString(w.RunID) || !decided(w.CandidateA) || !decided(w.CandidateB) {
			reason = "InvalidEvidence"
		} else if s.Phase != "Evaluating" {
			phase = "Evaluating"
		} else {
			phase = "Completed"
			s.CandidateA, s.CandidateB, s.EvidenceRef = w.CandidateA, w.CandidateB, w.RunID
		}
	case !now.Before(deadline):
		reason = "DeadlineExceeded"
	case w == nil:
		if s.Phase != "" && s.Phase != "Pending" {
			reason = "LostWorkerState"
		}
	case w.Stage == "Running" || w.Stage == "Baseline" || w.Stage == "Candidate":
		phase = w.Stage
	default:
		reason = "WorkerFailed"
	}
	if reason != "" {
		phase = "Inconclusive"
		s.CandidateA, s.CandidateB = "INCONCLUSIVE", "INCONCLUSIVE"
		s.EvidenceRef = ""
		if reason == "WorkerFailed" && w.Stage == "Error" && evidenceID.MatchString(w.RunID) {
			s.EvidenceRef = w.RunID
		}
	} else {
		reason = phase
	}
	s.Phase = phase
	finished := metav1.ConditionFalse
	if phase == "Completed" || phase == "Inconclusive" {
		finished = metav1.ConditionTrue
		s.Worker = nil
		cleanup := metav1.ConditionUnknown
		if w != nil && w.CleanupVerified {
			cleanup = metav1.ConditionTrue
		}
		condition(s, "CleanupVerified", cleanup, reason)
	}
	condition(s, "Finished", finished, reason)
	if finished == metav1.ConditionTrue {
		return 0
	}
	if phase == "Evaluating" {
		return time.Second
	}
	return deadline.Sub(now)
}

func decided(v api.Verdict) bool { return v == "PASS" || v == "FAIL" }

func condition(s *api.ValidationRunStatus, kind string, value metav1.ConditionStatus, reason string) {
	meta.SetStatusCondition(&s.Conditions, metav1.Condition{Type: kind, Status: value, Reason: reason,
		ObservedGeneration: s.ObservedGeneration, Message: "Experiment state is " + s.Phase + " (" + reason + ")"})
}
