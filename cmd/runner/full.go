package main

import (
	"context"
	"fmt"
	"io"

	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func testFull(ctx context.Context, out io.Writer) error {
	fmt.Fprintln(out, "=== Load and resources ===")
	first, err := experiment(ctx, dispatch.NewID(), evidence.RunTimeout, options{resources: true}, out)
	if first.RunID == "" {
		return err // No published evidence to reference.
	}
	var second evidence.Report
	if err == nil && ctx.Err() == nil && evidence.ReadyForRecovery(first) {
		fmt.Fprintln(out, "=== Pod recovery ===")
		second, err = experiment(ctx, dispatch.NewID(), evidence.RunTimeout, options{recovery: true}, out)
		if second.RunID == "" {
			return err
		}
	}
	result, dir, saveErr := evidence.SaveFull(first, second)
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
	return nil
}
