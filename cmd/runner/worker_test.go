package main

import (
	"errors"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	api "github.com/fahrimert/kube-verdict/api/v1alpha1"
	"github.com/fahrimert/kube-verdict/internal/control"
	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"github.com/fahrimert/kube-verdict/internal/evidence"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestWorkerTimeoutPreservesReport(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("test/sandbox", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("test/sandbox/run.sh", []byte("exec sleep 20\n"), 0600); err != nil {
		t.Fatal(err)
	}
	report, err := experiment(t.Context(), "kv-111111111111", 50*time.Millisecond, false, io.Discard)
	if err == nil || report.Failure == "" || report.Cleanup != evidence.Unverified ||
		report.Scenarios[2].Verdict != "INCONCLUSIVE" || !strings.Contains(report.Checks, "50ms for the runner") {
		t.Fatalf("unexpected timeout result: %+v, %v", report, err)
	}
}

func pending() *api.ValidationRun {
	timeout := int32(480)
	return &api.ValidationRun{
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: control.Namespace, Generation: 1, UID: "original", Finalizers: []string{control.Finalizer}},
		Spec:       api.ValidationRunSpec{Experiment: "readonly-demo", SandboxRef: "local-kind", TimeoutSeconds: &timeout},
		Status:     api.ValidationRunStatus{Phase: "Pending", ObservedGeneration: 1},
	}
}

func TestWorkerGate(t *testing.T) {
	if !accepted(pending()) {
		t.Fatal("rejected accepted request")
	}
	for name, mutate := range map[string]func(*api.ValidationRun){
		"unprotected":         func(r *api.ValidationRun) { r.Finalizers = nil },
		"not reconciled":      func(r *api.ValidationRun) { r.Status = api.ValidationRunStatus{} },
		"deleting":            func(r *api.ValidationRun) { now := metav1.Now(); r.DeletionTimestamp = &now },
		"other namespace":     func(r *api.ValidationRun) { r.Namespace = "foreign" },
		"stale generation":    func(r *api.ValidationRun) { r.Status.ObservedGeneration = 0 },
		"complete":            func(r *api.ValidationRun) { r.Status.Phase = "Completed" },
		"unpublished result":  func(r *api.ValidationRun) { r.Status.Worker = &api.WorkerObservation{Stage: "Finished"} },
		"worker failed":       func(r *api.ValidationRun) { r.Status.Worker = &api.WorkerObservation{Stage: "Error"} },
		"unsupported profile": func(r *api.ValidationRun) { r.Spec.SandboxRef = "production" },
		"short timeout":       func(r *api.ValidationRun) { *r.Spec.TimeoutSeconds = 59 },
	} {
		t.Run(name, func(t *testing.T) {
			r := pending()
			mutate(r)
			if accepted(r) {
				t.Fatal("worker would start an invalid request")
			}
		})
	}
}

func TestPublishFencesWorker(t *testing.T) {
	ctx := t.Context()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	run := pending()
	w := worker{Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(run).WithObjects(run).Build()}
	running := api.WorkerObservation{RunID: "kv-123456abcdef", Stage: "Running"}
	if err := w.publish(ctx, run, running); err != nil {
		t.Fatal(err)
	}
	wrong := running
	wrong.RunID = "kv-000000000000"
	if err := w.publish(ctx, run, wrong); !errors.Is(err, errStale) {
		t.Fatalf("changed run ID: %v", err)
	}
	replaced := run.DeepCopy()
	replaced.UID = "another"
	if err := w.publish(ctx, replaced, running); !errors.Is(err, errStale) {
		t.Fatalf("changed request UID: %v", err)
	}
	var saved api.ValidationRun
	if err := w.Get(ctx, client.ObjectKeyFromObject(run), &saved); err != nil {
		t.Fatal(err)
	}
	if saved.Status.Phase != "Pending" || saved.Status.Worker == nil || *saved.Status.Worker != running {
		t.Fatalf("unexpected status: %+v", saved.Status)
	}
}

func TestDeleteOnlyAcceptsCleanupForTheActiveClaim(t *testing.T) {
	ctx := t.Context()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	run := pending()
	run.Status.Worker = &api.WorkerObservation{RunID: "kv-123456abcdef", Stage: "Running"}
	// Reproduce the generation bump observed on a real Kind API server.
	deleting := run.DeepCopy()
	now := metav1.Now()
	deleting.DeletionTimestamp = &now
	deleting.Generation++
	w := worker{Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(run).WithObjects(deleting).Build()}
	for _, msg := range []api.WorkerObservation{
		{RunID: "kv-123456abcdef", Stage: "Running", CleanupVerified: true},
		{RunID: "kv-000000000000", Stage: "Error", CleanupVerified: true},
		{RunID: "kv-123456abcdef", Stage: "Error"},
	} {
		if err := w.publish(ctx, run, msg); !errors.Is(err, errStale) {
			t.Fatalf("unexpected deletion update %+v: %v", msg, err)
		}
	}
	receipt := api.WorkerObservation{RunID: "kv-123456abcdef", Stage: "Finished", CleanupVerified: true, CandidateB: "PASS"}
	changed := run.DeepCopy()
	*changed.Spec.TimeoutSeconds = 120
	if err := w.publish(ctx, changed, receipt); !errors.Is(err, errStale) {
		t.Fatalf("accepted changed spec: %v", err)
	}
	if err := w.publish(ctx, run, receipt); err != nil {
		t.Fatal(err)
	}
	var current api.ValidationRun
	if err := w.Get(ctx, client.ObjectKeyFromObject(run), &current); err != nil {
		t.Fatal(err)
	}
	got := current.Status.Worker
	if got == nil || got.Stage != "Error" || !got.CleanupVerified || got.CandidateB != "" || got.RunID != receipt.RunID {
		t.Fatalf("expected only the cleanup receipt, got %+v", got)
	}
}

func TestRestartAfterLostClaim(t *testing.T) {
	t.Chdir(t.TempDir())
	ctx := t.Context()
	run := pending()
	run.UID = "12345678-1111-2222-3333-444444444444"
	run.Status.Phase = "Running"
	run.Status.Worker = &api.WorkerObservation{RunID: "kv-123456abcdef", Stage: "Running"}
	w := newTestWorker(t, run)
	for range 2 {
		if err := w.poll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var current api.ValidationRun
	if err := w.Get(ctx, client.ObjectKeyFromObject(run), &current); err != nil {
		t.Fatal(err)
	}
	obs := current.Status.Worker
	if obs == nil || obs.RunID != run.Status.Worker.RunID || obs.Stage != "Error" || obs.CleanupVerified {
		t.Fatalf("unsafe restart with missing claim: %+v", obs)
	}
	if _, err := os.Stat("reports"); !os.IsNotExist(err) {
		t.Fatalf("worker allocated a new journal: %v", err)
	}
}

func TestRecoverOnlyCleanupAfterDeletionOrExpiry(t *testing.T) {
	t.Chdir(t.TempDir())
	const uid = "12345678-1111-2222-3333-444444444444"
	result, err := dispatch.Once(uid, func(id string) error {
		r := evidence.New(id, time.Now())
		r.Finished = time.Now().UTC()
		r.Cleanup = evidence.Verified
		r.Scenarios[1] = evidence.Scenario{Name: "candidate-a", Verdict: "FAIL"}
		r.Scenarios[2] = evidence.Scenario{Name: "candidate-b", Verdict: "PASS"}
		_, err := r.Save()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"deleting", "expired", "active"} {
		t.Run(state, func(t *testing.T) {
			run := pending()
			run.UID = uid
			run.Status.Phase = "Running"
			run.Status.Worker = &api.WorkerObservation{Stage: "Running", RunID: result.RunID}
			switch state {
			case "deleting":
				now := metav1.Now()
				run.DeletionTimestamp = &now
				run.Generation++
			case "expired":
				run.Status.Phase = "Inconclusive"
				run.Status.CandidateA, run.Status.CandidateB = "INCONCLUSIVE", "INCONCLUSIVE"
			}
			w := newTestWorker(t, run)
			if err := w.poll(t.Context()); err != nil {
				t.Fatal(err)
			}
			var current api.ValidationRun
			if err := w.Get(t.Context(), client.ObjectKeyFromObject(run), &current); err != nil {
				t.Fatal(err)
			}
			want := api.WorkerObservation{Stage: "Error", RunID: result.RunID, CleanupVerified: true}
			if state == "active" {
				want.Stage = "Finished"
				want.CandidateA, want.CandidateB = "FAIL", "PASS"
			}
			if got := current.Status.Worker; got == nil || *got != want {
				t.Fatalf("recovered %+v, want %+v", got, want)
			}
		})
	}
}

func newTestWorker(t *testing.T, run *api.ValidationRun) worker {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: control.Namespace, UID: "original"}}
	return worker{Client: fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(run).WithObjects(ns, run).Build(), namespaceUID: "original"}
}
