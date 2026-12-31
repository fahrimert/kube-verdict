package main

import (
	"context"
	"fmt"
	"io"

	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func testFull(ctx context.Context, out io.Writer, source *evidence.ReviewSource) error {
	var commit string
	if source != nil {
		commit = source.Commit
	}
	fmt.Fprintln(out, "=== Load and resources ===")
	first, err := experiment(ctx, dispatch.NewID(), evidence.RunTimeout, options{resources: true, commit: commit}, out)
	if first.RunID == "" {
		return err // No published evidence to reference.
	}
	var second evidence.Report
	if err == nil && ctx.Err() == nil && evidence.ReadyForRecovery(first) {
		fmt.Fprintln(out, "=== Pod recovery ===")
		second, err = experiment(ctx, dispatch.NewID(), evidence.RunTimeout, options{recovery: true, commit: commit}, out)
		if second.RunID == "" {
			return err
		}
	}
	if source != nil {
		current, err := reviewSource(ctx)
		if err != nil || current != *source {
			return fmt.Errorf("review withheld: source changed or could not be verified during the run")
		}
	}
	result, dir, saveErr := evidence.SaveFull(first, second, source)
	if saveErr != nil {
		return fmt.Errorf("INCONCLUSIVE: cannot publish combined verdict: %w", saveErr)
	}
	fmt.Fprintf(out, "Combined evidence: %s/report.md and %s/verdict.json\n", dir, dir)
	fmt.Fprintf(out, "Final candidate-b: %s — %s\n", result.Verdict, result.Reason)
	if err != nil {
		return err
	}
	if result.Verdict != validation.Pass {
		return fmt.Errorf("combined verdict: %s", result.Verdict)
	}
	if source != nil {
		fmt.Fprintf(out, "Local review: %s/report.md\nVerify with make check-review RUN=%s\n", dir, first.RunID)
	}
	return nil
}
