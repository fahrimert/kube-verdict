// Command runner evaluates the demo patches in a fresh, local Kind sandbox.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"time"

	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func main() {
	expectDemo := flag.Bool("expect-demo", false, "require the documented demo outcomes")
	var uid string
	requested := false
	flag.Func("request-uid", "run or observe a fixed demo by Kubernetes request UID", func(value string) error {
		requested, uid = true, value
		return nil
	})
	flag.Parse()
	var err error
	switch {
	case flag.NArg() != 0 || (requested && *expectDemo):
		flag.Usage()
		os.Exit(2)
	case requested:
		var status dispatch.Status
		status, err = dispatch.Once(uid, func(id string) error {
			return runExperiment(id, false, os.Stderr)
		})
		if status.UID != "" {
			if writeErr := json.NewEncoder(os.Stdout).Encode(status); writeErr != nil {
				fmt.Fprintln(os.Stderr, writeErr)
				os.Exit(1)
			}
		}
	default:
		err = run(*expectDemo, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(expectDemo bool, out io.Writer) error {
	return runExperiment(dispatch.NewID(), expectDemo, out)
}

func runExperiment(id string, expectDemo bool, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, evidence.RunTimeout)
	defer cancel()

	report := evidence.New(id, time.Now())
	cmd := exec.CommandContext(ctx, "bash", "test/sandbox/run.sh", "patches", report.RunID)
	// Let the sandbox's EXIT trap clean up the cluster on cancellation.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Minute
	cmd.Stderr = os.Stderr
	data, sandboxErr := cmd.Output()
	report.Finished = time.Now().UTC()
	evaluateRun(&report, data, sandboxErr)
	dir, err := report.Save()
	if err != nil {
		return fmt.Errorf("INCONCLUSIVE: cannot save report for %s: %w", report.RunID, err)
	}
	fmt.Fprintf(out, "Evidence: %s/report.md and %s/evidence.json\n", dir, dir)
	if report.Failure != "" {
		return fmt.Errorf("INCONCLUSIVE: %s", report.Failure)
	}
	results := report.Scenarios[1:]
	for _, r := range results {
		fmt.Fprintf(out, "%s: %s — %s\n", r.Name, r.Verdict, r.Reason)
	}
	if results[0].Verdict == validation.Inconclusive || results[1].Verdict == validation.Inconclusive {
		return fmt.Errorf("incomplete comparison")
	}
	if expectDemo && (results[0].Verdict != validation.Fail || results[1].Verdict != validation.Pass) {
		return fmt.Errorf("unexpected demo outcomes")
	}
	return nil
}
