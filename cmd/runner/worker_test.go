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
	"github.com/fahrimert/kube-verdict/internal/evidence"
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
		ObjectMeta: metav1.ObjectMeta{Name: "demo", Namespace: control.Namespace, Generation: 1, UID: "original"},
		Spec:       api.ValidationRunSpec{Experiment: "readonly-demo", SandboxRef: "local-kind", TimeoutSeconds: &timeout},
		Status:     api.ValidationRunStatus{Phase: "Pending", ObservedGeneration: 1},
	}
}

func TestWorkerGate(t *testing.T) {
	if !accepted(pending()) {
		t.Fatal("rejected accepted request")
	}
	for name, mutate := range map[string]func(*api.ValidationRun){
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
