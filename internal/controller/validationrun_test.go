package controller

import (
	"slices"
	"testing"
	"time"

	api "github.com/fahrimert/kube-verdict/api/v1alpha1"
	"github.com/fahrimert/kube-verdict/internal/control"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func request() *api.ValidationRun {
	seconds := int32(120)
	return &api.ValidationRun{
		ObjectMeta: metav1.ObjectMeta{Namespace: control.Namespace, Name: "demo", UID: "one", Generation: 1, CreationTimestamp: metav1.Now()},
		Spec:       api.ValidationRunSpec{Experiment: "readonly-demo", SandboxRef: "local-kind", TimeoutSeconds: &seconds},
	}
}

func finished() *api.WorkerObservation {
	return &api.WorkerObservation{Stage: "Finished", RunID: "kv-111111111111", CleanupVerified: true, CandidateA: "FAIL", CandidateB: "PASS"}
}

func TestReconcileAfterRestart(t *testing.T) {
	ctx := t.Context()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: control.Namespace, UID: "original"}}
	r := request()
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(r).WithObjects(ns, r).Build()
	key := client.ObjectKeyFromObject(r)
	reconcile := func(uid string) error {
		// Construct a new reconciler every time. Only API state survives.
		rec := Reconciler{Client: c, Reader: c, NamespaceUID: uid}
		_, err := rec.Reconcile(ctx, ctrl.Request{NamespacedName: key})
		return err
	}
	if err := reconcile("other"); err == nil {
		t.Fatal("accepted wrong namespace UID")
	}
	step := func(phase string) {
		t.Helper()
		if err := reconcile("original"); err != nil {
			t.Fatal(err)
		}
		if err := c.Get(ctx, key, r); err != nil {
			t.Fatal(err)
		}
		if r.Status.Phase != phase {
			t.Fatalf("expected %s got %+v", phase, r.Status)
		}
	}
	step("Pending")
	if !slices.Contains(r.Finalizers, control.Finalizer) {
		t.Fatal("request accepted before finalizer registration")
	}
	for _, p := range []string{"Running", "Baseline", "Candidate", "Finished"} {
		r.Status.Worker = finished()
		if p != "Finished" {
			r.Status.Worker = &api.WorkerObservation{Stage: p, RunID: "kv-111111111111"}
		}
		if err := c.Status().Update(ctx, r); err != nil {
			t.Fatal(err)
		}
		if p != "Finished" {
			step(p)
		}
	}
	step("Evaluating")
	step("Completed")
	revision := r.ResourceVersion
	step("Completed")
	if r.ResourceVersion != revision || r.Status.Worker != nil || r.Status.CandidateA != "FAIL" || r.Status.CandidateB != "PASS" ||
		!meta.IsStatusConditionTrue(r.Status.Conditions, "CleanupVerified") || !meta.IsStatusConditionTrue(r.Status.Conditions, "Finished") {
		t.Fatalf("incorrect terminal state: %+v", r.Status)
	}
}

func TestNoPassOnUnverifiedInput(t *testing.T) {
	for name, mutate := range map[string]func(*api.ValidationRun){
		"invalid sandbox":    func(r *api.ValidationRun) { r.Spec.SandboxRef = "other" },
		"unknown experiment": func(r *api.ValidationRun) { r.Spec.Experiment = "other" },
		"expired": func(r *api.ValidationRun) {
			r.Status.Worker = nil
			r.CreationTimestamp = metav1.NewTime(time.Now().Add(-time.Hour))
		},
		"missing cleanup": func(r *api.ValidationRun) { r.Status.Worker.CleanupVerified = false },
		"worker stopped":  func(r *api.ValidationRun) { r.Status.Worker = &api.WorkerObservation{Stage: "Error"} },
		"no receipt for claim": func(r *api.ValidationRun) {
			r.Status.Worker = &api.WorkerObservation{Stage: "Error", RunID: "kv-111111111111"}
		},
		"changed generation": func(r *api.ValidationRun) { r.Generation++ },
		"missing verdict":    func(r *api.ValidationRun) { r.Status.Worker.CandidateA = "" },
		"invalid evidence":   func(r *api.ValidationRun) { r.Status.Worker.RunID = "../bad" },
		"missing timeout":    func(r *api.ValidationRun) { r.Spec.TimeoutSeconds = nil },
		"oversized timeout":  func(r *api.ValidationRun) { *r.Spec.TimeoutSeconds = 601 },
	} {
		t.Run(name, func(t *testing.T) {
			r := request()
			r.Status.Worker = finished()
			mutate(r)
			if delay := advance(r, time.Now()); delay != 0 || r.Status.Phase != "Inconclusive" || r.Status.CandidateA != "INCONCLUSIVE" ||
				r.Status.CandidateB != "INCONCLUSIVE" || r.Status.EvidenceRef != "" {
				t.Fatalf("unsafe result %+v", r.Status)
			}
		})
	}
}

func TestFailedExperimentKeepsEvidence(t *testing.T) {
	r := request()
	r.Status.Worker = &api.WorkerObservation{Stage: "Error", RunID: "kv-222222222222", CleanupVerified: true}
	advance(r, time.Now())
	if r.Status.Phase != "Inconclusive" || r.Status.EvidenceRef != "kv-222222222222" ||
		!meta.IsStatusConditionTrue(r.Status.Conditions, "CleanupVerified") || r.Status.CandidateB != "INCONCLUSIVE" {
		t.Fatalf("lost failure evidence: %+v", r.Status)
	}
}

func TestDeletionWaitsForVerifiedCleanup(t *testing.T) {
	ctx := t.Context()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: control.Namespace, UID: "original"}}
	for _, tc := range []struct {
		name   string
		phase  string
		worker *api.WorkerObservation
		hold   bool
	}{
		{"pending", "Pending", nil, false},
		{"claim before phase change", "Pending", &api.WorkerObservation{Stage: "Running", RunID: "kv-111111111111"}, true},
		{"lost claim", "Running", nil, true},
		{"error with no proof", "Running", &api.WorkerObservation{Stage: "Error", RunID: "kv-111111111111"}, true},
		{"premature receipt", "Baseline", &api.WorkerObservation{Stage: "Baseline", RunID: "kv-111111111111", CleanupVerified: true}, true},
		{"missing id", "Baseline", &api.WorkerObservation{Stage: "Error", CleanupVerified: true}, true},
		{"cancelled", "Baseline", &api.WorkerObservation{Stage: "Error", RunID: "kv-111111111111", CleanupVerified: true}, false},
		{"finished", "Evaluating", finished(), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := request()
			const foreign = "other.example/keep"
			r.Finalizers = []string{foreign, control.Finalizer}
			r.Status = api.ValidationRunStatus{ObservedGeneration: 1, Phase: tc.phase, Worker: tc.worker}
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(r).WithObjects(ns, r).Build()
			if err := c.Delete(ctx, r); err != nil {
				t.Fatal(err)
			}
			key := client.ObjectKeyFromObject(r)
			for range 2 {
				rec := Reconciler{Client: c, Reader: c, NamespaceUID: "original"}
				if _, err := rec.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.Get(ctx, key, r); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(r.Finalizers, foreign) || slices.Contains(r.Finalizers, control.Finalizer) != tc.hold {
				t.Fatalf("unexpected finalizers %v", r.Finalizers)
			}
		})
	}
}

func TestDeadlineRetainsUnverifiedClaim(t *testing.T) {
	r := request()
	r.Status.Phase = "Running"
	r.Status.Worker = &api.WorkerObservation{Stage: "Running", RunID: "kv-111111111111"}
	advance(r, time.Now().Add(time.Hour))
	if r.Status.Phase != "Inconclusive" || r.Status.Worker == nil || !meta.IsStatusConditionPresentAndEqual(r.Status.Conditions, "CleanupVerified", metav1.ConditionUnknown) {
		t.Fatalf("lost active claim or assumed cleanup: %+v", r.Status)
	}
	ctx := t.Context()
	scheme := runtime.NewScheme()
	if err := api.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := corev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: control.Namespace, UID: "original"}}
	r.Finalizers = []string{control.Finalizer}
	r.Status.Worker = finished()
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(r).WithObjects(ns, r).Build()
	rec := Reconciler{Client: c, Reader: c, NamespaceUID: "original"}
	key := client.ObjectKeyFromObject(r)
	if _, err := rec.Reconcile(ctx, ctrl.Request{NamespacedName: key}); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, key, r); err != nil {
		t.Fatal(err)
	}
	if r.Status.Phase != "Inconclusive" || r.Status.CandidateB != "INCONCLUSIVE" || r.Status.Worker != nil ||
		!meta.IsStatusConditionTrue(r.Status.Conditions, "CleanupVerified") {
		t.Fatalf("late receipt changed verdicts or lost cleanup: %+v", r.Status)
	}
}
