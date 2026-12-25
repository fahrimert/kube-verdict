package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	api "github.com/fahrimert/kube-verdict/api/v1alpha1"
	"github.com/fahrimert/kube-verdict/internal/control"
	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// One local worker uses one sandbox at a time. It cannot accept arbitrary
// commands, manifests or target clusters from a ValidationRun.
type worker struct {
	client.Client
	namespaceUID string
}

func serve(ctx context.Context, name, uid string) error {
	config, scheme, err := control.Connect(ctx, name, uid)
	if err != nil {
		return err
	}
	config.Timeout = 10 * time.Second
	c, err := client.New(config, client.Options{Scheme: scheme})
	if err != nil {
		return err
	}
	w := worker{c, uid}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			if err := w.poll(ctx); err != nil && ctx.Err() == nil {
				fmt.Fprintln(os.Stderr, "Worker:", err)
			}
		}
	}
}

func accepted(run *api.ValidationRun) bool {
	if run.DeletionTimestamp != nil || run.Status.ObservedGeneration != run.Generation || !slices.Contains(run.Finalizers, control.Finalizer) {
		return false
	}
	if _, ok := control.Timeout(run); !ok {
		return false
	}
	if obs := run.Status.Worker; obs != nil && (obs.Stage == "Finished" || obs.Stage == "Error") {
		return false
	}
	switch run.Status.Phase {
	case "Pending", "Running", "Baseline", "Candidate":
		return true
	}
	return false
}

func (w worker) poll(ctx context.Context) error {
	var runs api.ValidationRunList
	if err := w.List(ctx, &runs, client.InNamespace(control.Namespace)); err != nil {
		return err
	}
	for i := range runs.Items {
		run := &runs.Items[i]
		old := run.Status.Worker
		active := accepted(run)
		// A worker can stop after teardown but before the final status update.
		// Deleting and expired requests may only recover a cleanup receipt.
		late := (run.DeletionTimestamp != nil || run.Status.Phase == "Inconclusive") &&
			old != nil && old.RunID != "" && !old.CleanupVerified && slices.Contains(run.Finalizers, control.Finalizer)
		if !active && !late {
			continue
		}
		if err := control.VerifyNamespace(ctx, w.Client, w.namespaceUID); err != nil {
			return err
		}
		var status dispatch.Status
		var err error
		uid := string(run.UID)
		switch {
		case old != nil:
			status, err = dispatch.Recover(uid, old.RunID)
		case run.Status.Phase == "Pending":
			timeout, _ := control.Timeout(run)
			status, err = dispatch.Once(uid, func(id string) error {
				return w.execute(ctx, run, id, timeout)
			})
		default:
			continue
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if status.Phase == dispatch.Running || (late && !status.CleanupVerified) {
			continue
		}
		out := api.WorkerObservation{Stage: "Error", RunID: status.RunID, CleanupVerified: status.CleanupVerified}
		if old != nil && !status.CleanupVerified {
			// Preserve the original ID for manual inspection even if the
			// journal is damaged. No evidence reference is safe to publish.
			out.RunID = old.RunID
		}
		if err == nil && status.Phase == dispatch.Completed && active {
			out.Stage = "Finished"
			out.CandidateA, out.CandidateB = api.Verdict(status.A), api.Verdict(status.B)
		} else if err != nil {
			fmt.Fprintln(os.Stderr, "Experiment inconclusive:", err)
		}
		return w.publish(ctx, run, out)
	}
	return nil
}

var errStale = errors.New("request deleted, replaced or no longer active")

func (w worker) current(ctx context.Context, run *api.ValidationRun) (*api.ValidationRun, error) {
	var current api.ValidationRun
	if err := w.Get(ctx, client.ObjectKeyFromObject(run), &current); err != nil {
		return nil, err
	}
	// The API server can increment generation when marking a CR for
	// deletion. Only the original immutable spec may receive a cleanup ack.
	deleting := current.DeletionTimestamp != nil && current.Generation == run.Generation+1
	if current.UID != run.UID || (current.Generation != run.Generation && !deleting) ||
		!reflect.DeepEqual(current.Spec, run.Spec) || !slices.Contains(current.Finalizers, control.Finalizer) {
		return nil, errStale
	}
	return &current, nil
}

func (w worker) publish(ctx context.Context, run *api.ValidationRun, obs api.WorkerObservation) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current, err := w.current(ctx, run)
		if err != nil {
			return err
		}
		old := current.Status.Worker
		if old != nil && old.RunID != "" && old.RunID != obs.RunID {
			return errStale
		}
		if !accepted(current) {
			// After deletion or expiry only acknowledge teardown of the same claim.
			if (current.DeletionTimestamp == nil && current.Status.Phase != "Inconclusive") ||
				old == nil || old.RunID == "" || old.CleanupVerified || !obs.CleanupVerified ||
				(obs.Stage != "Error" && obs.Stage != "Finished") {
				return errStale
			}
			obs = api.WorkerObservation{Stage: "Error", RunID: obs.RunID, CleanupVerified: true}
		}
		current.Status.Worker = &obs
		return w.Status().Update(ctx, current)
	})
}

func (w worker) execute(ctx context.Context, run *api.ValidationRun, id string, timeout time.Duration) error {
	progress := api.WorkerObservation{Stage: "Running", RunID: id}
	if err := w.publish(ctx, run, progress); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := experiment(ctx, id, timeout, options{}, os.Stderr)
		done <- err
	}()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return err
		case <-ctx.Done():
			return <-done
		case <-ticker.C:
			// Deletion must interrupt even a long step with no progress changes.
			current, err := w.current(ctx, run)
			if err != nil || !accepted(current) || current.Status.Worker == nil || current.Status.Worker.RunID != id {
				cancel()
				return <-done
			}
			// Observe the phase written only by the trusted sandbox script.
			data, _ := os.ReadFile(filepath.Join(".tools", id, "phase"))
			next := progress
			switch strings.TrimSpace(string(data)) {
			case "baseline":
				next.Stage = "Baseline"
			case "candidate-a", "candidate-b":
				next.Stage = "Candidate"
			}
			if next != progress {
				if err := w.publish(ctx, run, next); err != nil {
					if errors.Is(err, errStale) || client.IgnoreNotFound(err) == nil {
						cancel()
						return <-done
					}
					fmt.Fprintln(os.Stderr, "Progress update failed:", err)
				} else {
					progress = next
				}
			}
		}
	}
}
