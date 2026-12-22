// Command runner evaluates the demo patches in a fresh, local Kind sandbox.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/fahrimert/kube-verdict/internal/validation"
)

func main() {
	expectDemo := flag.Bool("expect-demo", false, "require the documented demo outcomes")
	flag.Parse()
	if err := run(*expectDemo, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(expectDemo bool, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "test/sandbox/run.sh", "patches")
	// Let the sandbox's EXIT trap clean up the cluster on cancellation.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Minute
	cmd.Stderr = os.Stderr
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("INCONCLUSIVE: sandbox, measurement or cleanup failed: %w", err)
	}
	// Publish decisions only after the sandbox has exited successfully.
	results, err := evaluateRun(data)
	if err != nil {
		return fmt.Errorf("INCONCLUSIVE: %w", err)
	}
	for _, r := range results {
		fmt.Fprintf(out, "%s: %s — %s\n", r.scenario, r.decision.Verdict, r.decision.Reason)
	}
	if results[0].decision.Verdict == validation.Inconclusive || results[1].decision.Verdict == validation.Inconclusive {
		return fmt.Errorf("incomplete comparison")
	}
	if expectDemo && (results[0].decision.Verdict != validation.Fail || results[1].decision.Verdict != validation.Pass) {
		return fmt.Errorf("unexpected demo outcomes")
	}
	return nil
}
