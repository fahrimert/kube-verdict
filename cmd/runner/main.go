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
	"github.com/fahrimert/kube-verdict/internal/proposal"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

type options struct {
	commit     string
	resources  bool
	recovery   bool
	load       bool
	single     bool
	expectDemo bool
	revise     revisionRule
}

func main() {
	review := flag.Bool("review", false, "draft a local review after two matching runs on committed manifests")
	var check string
	flag.Func("check-review", "verify the review for a resource run ID against HEAD and local reports", func(value string) error {
		if value == "" {
			return fmt.Errorf("resource run ID required")
		}
		check = value
		return nil
	})
	full := flag.Bool("test-full", false, "combine the fixed demo checks for B in two sequential Kind runs")
	resources := flag.Bool("test-resources", false, "measure server CPU per request and sampled RSS under the fixed demo load")
	recovery := flag.Bool("test-recovery", false, "delete one verified demo Pod each for baseline and B and measure recovery")
	load := flag.Bool("test-load", false, "compare baseline and B under a fixed local HTTP workload")
	paired := flag.Bool("compare-feedback", false, "compare one attempt with one allowed revision in separate Kind clusters")
	feedback := flag.Bool("feedback", false, "generate one local revision only for a verified read-only /tmp failure")
	worker := flag.Bool("worker", false, "process accepted ValidationRuns from a verified local control plane")
	controlName := flag.String("control-name", "", "verified local Kind control cluster")
	namespaceUID := flag.String("namespace-uid", "", "verified UID of kv-requests")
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
	case flag.NArg() != 0 || (requested && *worker) ||
		((*review || check != "" || *full || *paired || *load || *recovery || *resources) && flag.NFlag() != 1) ||
		((*feedback || *expectDemo) && (requested || *worker)) ||
		(!*worker && (*controlName != "" || *namespaceUID != "")):
		flag.Usage()
		os.Exit(2)
	case *full, *paired, *review, check != "":
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		switch {
		case *paired:
			err = compareFeedback(ctx, os.Stdout)
		case *review, check != "":
			err = reviewDemo(ctx, check, os.Stdout)
		default:
			err = testFull(ctx, os.Stdout, nil)
		}
	case *worker:
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		err = serve(ctx, *controlName, *namespaceUID)
	case requested:
		var status dispatch.Status
		status, err = dispatch.Once(uid, func(id string) error {
			return runExperiment(id, options{}, os.Stderr)
		})
		if status.UID != "" {
			if writeErr := json.NewEncoder(os.Stdout).Encode(status); writeErr != nil {
				fmt.Fprintln(os.Stderr, writeErr)
				os.Exit(1)
			}
		}
	default:
		opts := options{expectDemo: *expectDemo, load: *load, recovery: *recovery, resources: *resources}
		if *feedback {
			opts.revise = proposal.Revise
		}
		err = runExperiment(dispatch.NewID(), opts, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func runExperiment(id string, opts options, out io.Writer) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	_, err := experiment(ctx, id, evidence.RunTimeout, opts, out)
	return err
}

// Return a nonempty report only if its evidence bundle was published.
func experiment(parent context.Context, id string, timeout time.Duration, opts options, out io.Writer) (evidence.Report, error) {
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()

	report := evidence.NewWithTimeout(id, time.Now(), timeout)
	report.SourceCommit = opts.commit
	cmd := exec.CommandContext(ctx, "bash", "test/sandbox/run.sh", "patches", report.RunID)
	// Let the sandbox's EXIT trap clean up the cluster on cancellation.
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 5 * time.Minute
	cmd.Stderr = os.Stderr
	var data []byte
	var sandboxErr error
	if opts.single {
		report.SingleAttempt = true
		cmd.Args = append(cmd.Args, "single")
		data, sandboxErr = cmd.Output()
	} else if opts.revise != nil {
		report.Feedback = &evidence.Feedback{}
		data, sandboxErr = runFeedback(cmd, report.Feedback, opts.revise)
	} else {
		if opts.resources {
			report.Load = &evidence.LoadComparison{}
			report.Resources = &evidence.ResourceComparison{}
			cmd.Args = append(cmd.Args, "resources")
		} else if opts.load {
			report.Load = &evidence.LoadComparison{}
			cmd.Args = append(cmd.Args, "load")
		} else if opts.recovery {
			report.Recovery = &evidence.RecoveryComparison{}
			cmd.Args = append(cmd.Args, "recovery")
		}
		if opts.commit != "" {
			cmd.Args = append(cmd.Args, opts.commit)
		}
		data, sandboxErr = cmd.Output()
	}
	if ctx.Err() != nil {
		sandboxErr = ctx.Err()
	}
	report.Finished = time.Now().UTC()
	evaluateRun(&report, data, sandboxErr)
	dir, err := report.Save()
	if err != nil {
		return evidence.Report{}, fmt.Errorf("INCONCLUSIVE: cannot save report for %s: %w", report.RunID, err)
	}
	fmt.Fprintf(out, "Evidence: %s/report.md and %s/evidence.json\n", dir, dir)
	if report.Failure != "" {
		return report, fmt.Errorf("INCONCLUSIVE: %s", report.Failure)
	}
	results := report.Scenarios[1:]
	for _, r := range results {
		fmt.Fprintf(out, "%s: %s — %s\n", r.Name, r.Verdict, r.Reason)
	}
	if l := report.Load; l != nil {
		fmt.Fprintf(out, "Load: %s — %s\n", l.Verdict, l.Reason)
		if l.Verdict != validation.Pass {
			return report, fmt.Errorf("load comparison: %s", l.Verdict)
		}
	}
	if r := report.Resources; r != nil {
		fmt.Fprintf(out, "Resources: %s — %s\n", r.Verdict, r.Reason)
		if r.Verdict != validation.Pass {
			return report, fmt.Errorf("resource comparison: %s", r.Verdict)
		}
	}
	if r := report.Recovery; r != nil {
		fmt.Fprintf(out, "Pod recovery: %s — %s\n", r.Verdict, r.Reason)
		if r.Verdict != validation.Pass {
			return report, fmt.Errorf("pod recovery: %s", r.Verdict)
		}
	}
	for _, r := range results {
		if r.Verdict == validation.Inconclusive {
			return report, fmt.Errorf("incomplete comparison")
		}
	}
	if opts.expectDemo && (len(results) != 2 || results[0].Verdict != validation.Fail || results[1].Verdict != validation.Pass) {
		return report, fmt.Errorf("unexpected demo outcomes")
	}
	return report, nil
}
