// Package evidence publishes local demo results without retaining raw sandbox data.
package evidence

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

const (
	readOnlyTemp = "Read-only filesystem while creating a file in /tmp"
	RunTimeout   = 10 * time.Minute
	Verified     = "VERIFIED"
	Unverified   = "UNVERIFIED"
	Unknown      = "UNKNOWN"
)

var (
	runID  = regexp.MustCompile(`^kv-[a-f0-9]{12}$`)
	digest = regexp.MustCompile(`^sha256:[a-f0-9]{64}$`)
)

// Feedback records instructions sent, independently of the observed outcome.
type Feedback struct {
	Trigger   string `json:"trigger,omitempty"`
	Revisions int    `json:"revisions"`
	Rejected  bool   `json:"rejected,omitempty"`
}

type Report struct {
	SourceCommit  string              `json:"source_commit,omitempty"`
	Resources     *ResourceComparison `json:"resources,omitempty"`
	Recovery      *RecoveryComparison `json:"recovery,omitempty"`
	Load          *LoadComparison     `json:"load,omitempty"`
	SingleAttempt bool                `json:"single_attempt,omitempty"`
	Feedback      *Feedback           `json:"feedback,omitempty"`
	RunID         string              `json:"run_id"` // Also the name of the local Kind cluster.
	Started       time.Time           `json:"started_at"`
	Finished      time.Time           `json:"finished_at"`
	Cleanup       string              `json:"cleanup"`
	Failure       string              `json:"run_error,omitempty"`
	Scenarios     []Scenario          `json:"scenarios"`
	Checks        string              `json:"criteria"`
	Resilience    validation.Check    `json:"resilience"`
	Cost          validation.Check    `json:"cost"`
}

type Scenario struct {
	Name            string              `json:"name"`
	Configuration   string              `json:"configuration"`
	Manifest        string              `json:"manifest_digest"`
	Image           string              `json:"image_digest"`
	Kyverno         *kyverno.Assessment `json:"kyverno,omitempty"`
	ManifestAllowed validation.Check    `json:"manifest_allowed"`
	Policy          validation.Check    `json:"policy"`
	Readiness       validation.Check    `json:"readiness"`
	HTTP            validation.Check    `json:"http_smoke"`
	Exit            *int                `json:"startup_exit_code,omitempty"`
	StartupError    string              `json:"startup_error,omitempty"`
	Verdict         validation.Verdict  `json:"verdict,omitempty"`
	Reason          string              `json:"reason,omitempty"`
}

func New(id string, started time.Time) Report {
	return NewWithTimeout(id, started, RunTimeout)
}

func NewWithTimeout(id string, started time.Time, timeout time.Duration) Report {
	return Report{
		Scenarios: make([]Scenario, 3),
		RunID:     id, Started: started.UTC(), Cleanup: Unverified,
		Resilience: validation.NotRun, Cost: validation.NotRun,
		Checks: fmt.Sprintf("Kyverno must fail the baseline and pass each candidate on the submitted JSON. Candidates must match the allowed changes, enforce readOnlyRootFilesystem on the live Pod, reach Pod Ready and return HTTP 200 with body 'ok' from /healthz, /readyz and /smoke. "+
			"The Pod observation window is 60s. Timeouts are 5s per poll, 2s per HTTP request and %s for the runner.", timeout),
	}
}

func safeDigest(value string) string {
	if !digest.MatchString(value) {
		return Unknown
	}
	return value
}

func check(c validation.Check) validation.Check {
	if c == "" {
		return Unknown
	}
	return c
}

// Keep only normalized checks and a recognized failure category. Never pass
// raw Pod logs, image references or command errors to the report writers.
func Observed(name, manifest string, o validation.Observation) Scenario {
	s := Scenario{
		Name: name, Manifest: safeDigest(manifest), Image: safeDigest(o.ImageDigest),
		Configuration: Unknown, ManifestAllowed: Unknown,
		Policy: check(o.Policy), Readiness: check(o.Readiness), HTTP: check(o.Smoke),
		Exit: o.StartupExitCode,
	}
	// The sandbox checks the exact mounts and root setting before emitting
	// each observation. Do not describe a planned case as observed.
	switch {
	case name == "baseline" && o.Policy == validation.Failed:
		s.Configuration = "Writable root filesystem, no added volume"
	case name == "candidate-a" && o.Policy == validation.Passed:
		s.Configuration = "Read-only root filesystem, no added volume"
	case name == "candidate-b" && o.Policy == validation.Passed:
		s.Configuration = "Read-only root filesystem with a writable 16 MiB memory-backed emptyDir at /tmp"
	}
	if o.ReadOnlyTempError {
		s.StartupError = readOnlyTemp
	} else if s.Exit != nil {
		s.StartupError = Unknown
	}
	return s
}

// PolicyVerified requires both the static check and the observed Pod setting.
func (s Scenario) PolicyVerified() bool {
	result, live := "pass", validation.Passed
	switch s.Name {
	case "baseline":
		result, live = "fail", validation.Failed
	case "candidate-a", "candidate-b":
	default:
		return false
	}
	return s.ManifestAllowed == validation.Passed && digest.MatchString(s.Manifest) &&
		s.Kyverno != nil && *s.Kyverno == kyverno.Expected(s.Manifest, result) && s.Policy == live
}

func (r Report) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# KubeVerdict · local Kind run `%s`\n\n", r.RunID)
	fmt.Fprintf(&b, "%s to %s · Cleanup **%s**\n\n", r.Started.Format(time.RFC3339Nano), r.Finished.Format(time.RFC3339Nano), r.Cleanup)
	if r.SingleAttempt {
		b.WriteString("Single attempt · No revision allowed\n\n")
	}
	if f := r.Feedback; f != nil {
		fmt.Fprintf(&b, "Local feedback · %d of 1 revision requested", f.Revisions)
		if f.Rejected {
			b.WriteString(" · Revision rejected before submission")
		}
		if f.Trigger != "" {
			fmt.Fprintf(&b, " · Trigger `%s`", f.Trigger)
		}
		b.WriteString("\n\n")
	}
	if r.Failure != "" {
		fmt.Fprintf(&b, "**Run error** — %s\n\n", r.Failure)
	}
	b.WriteString("| Scenario | Allowed manifest | Kyverno | Live policy | Ready | HTTP smoke | Verdict |\n|---|---|---|---|---|---|---|\n")
	for _, s := range r.Scenarios {
		v := string(s.Verdict)
		if v == "" {
			v = "Reference"
		}
		static := Unknown
		if s.Kyverno != nil {
			static = s.Kyverno.Result
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s | **%s** |\n", s.Name, s.ManifestAllowed, static, s.Policy, s.Readiness, s.HTTP, v)
	}
	b.WriteString("\nThe baseline should violate the policy while remaining healthy. UNKNOWN means evidence was missing or unreliable. NOT_RUN means a check was skipped.\n")
	for _, s := range r.Scenarios {
		fmt.Fprintf(&b, "\n## %s\n\n%s\n\n", s.Name, s.Configuration)
		if k := s.Kyverno; k != nil {
			fmt.Fprintf(&b, "- Kyverno `%s` on `%s/%s` — %s\n- Scanned JSON `%s`\n\n", k.Policy, k.Target.Namespace, k.Target.Name, k.Result, k.ManifestDigest)
		}
		if s.Reason != "" {
			fmt.Fprintf(&b, "%s\n\n", s.Reason)
		}
		if s.Exit != nil {
			fmt.Fprintf(&b, "- Startup exit %d — %s\n", *s.Exit, s.StartupError)
		}
		fmt.Fprintf(&b, "- Deployment JSON `%s`\n- Runtime image `%s`\n", s.Manifest, s.Image)
	}
	if r.Load != nil {
		r.Load.writeMarkdown(&b)
	}
	if r.Resources != nil {
		r.Resources.writeMarkdown(&b)
	}
	if r.Recovery != nil {
		r.Recovery.writeMarkdown(&b)
	}
	fmt.Fprintf(&b, "\n## Scope\n\n%s\n\nResults apply only to this experiment. Resilience **%s** · Cost **%s**\n", r.Checks, r.Resilience, r.Cost)
	return b.String()
}

// Publish both formats together, once the complete run has been recorded.
func (r Report) Save() (string, error) {
	if !runID.MatchString(r.RunID) {
		return "", errors.New("invalid run ID")
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", err
	}
	return publish(r.RunID, "evidence.json", data, r.markdown())
}

// Callers validate the run ID before deriving a destination name.
func publish(name, jsonName string, data []byte, markdown string) (string, error) {
	const root = "reports"
	if err := os.MkdirAll(root, 0700); err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp(root, ".pending-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, jsonName), append(data, '\n'), 0600); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "report.md"), []byte(markdown), 0600); err != nil {
		return "", err
	}
	dest := filepath.Join(root, name)
	if err := os.Rename(dir, dest); err != nil {
		return "", err
	}
	return dest, nil
}
