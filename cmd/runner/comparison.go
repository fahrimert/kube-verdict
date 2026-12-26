package main

import (
	"context"
	"fmt"
	"io"

	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/proposal"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

// Run sequentially. A failed measurement or teardown stops the comparison.
func compareFeedback(ctx context.Context, out io.Writer) error {
	fmt.Fprintln(out, "=== Single attempt ===")
	single, err := experiment(ctx, dispatch.NewID(), evidence.RunTimeout, options{single: true}, out)
	if err != nil {
		return fmt.Errorf("single attempt: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	fmt.Fprintln(out, "=== One revision allowed ===")
	revised, err := experiment(ctx, dispatch.NewID(), evidence.RunTimeout, options{revise: proposal.Revise}, out)
	if err != nil {
		return fmt.Errorf("feedback run: %w", err)
	}
	dir, err := evidence.SaveComparison(single, revised)
	if err != nil {
		return fmt.Errorf("INCONCLUSIVE: %w", err)
	}
	fmt.Fprintf(out, "Comparison: %s/report.md and %s/comparison.json\n", dir, dir)
	if revised.Scenarios[2].Verdict != validation.Pass {
		return fmt.Errorf("the demo revision did not pass")
	}
	return nil
}
