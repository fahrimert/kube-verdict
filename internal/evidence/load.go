package evidence

import (
	"fmt"
	"strings"

	"github.com/fahrimert/kube-verdict/internal/load"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

// LoadComparison is separate from the existing policy and smoke verdicts.
type LoadComparison struct {
	Criteria  string             `json:"criteria"`
	Baseline  *load.Summary      `json:"baseline,omitempty"`
	Candidate *load.Summary      `json:"candidate_b,omitempty"`
	LimitUS   int64              `json:"limit_us,omitempty"`
	Verdict   validation.Verdict `json:"verdict"`
	Reason    string             `json:"reason"`
}

// CompareLoad runs only after the ordinary scenario checks and cleanup.
func (r *Report) CompareLoad(base, candidate *load.Samples) {
	l := &LoadComparison{
		Criteria: fmt.Sprintf("One local /smoke client, at least %s between starts, %d warmup requests, %d rounds of %d requests. Require HTTP 200 and exact ok with newline. Timeouts %s per request and %s per workload. Compare the median of round p95s with baseline plus the larger of 25%% or 2 ms.", load.Interval, load.Warmup, load.Rounds, load.Requests, load.RequestTimeout, load.Timeout),
		Verdict:  validation.Inconclusive,
		Reason:   "The fixed demo checks or cleanup could not be confirmed.",
	}
	r.Load = l
	if r.Failure != "" || r.Cleanup != Verified || len(r.Scenarios) != 3 ||
		r.Scenarios[1].Verdict != validation.Fail || r.Scenarios[1].StartupError != readOnlyTemp ||
		r.Scenarios[2].Verdict != validation.Pass {
		return
	}
	l.Baseline, l.Candidate = load.Summarize(base), load.Summarize(candidate)
	switch {
	case l.Baseline == nil || l.Candidate == nil:
		l.Reason = "Missing or incomplete load samples."
		return
	case l.Baseline.Failed > 0:
		l.Reason = "Baseline returned invalid responses under load."
		return
	}
	ref := l.Baseline.MedianP95US
	l.LimitUS = ref + max(ref/4, 2000)
	switch {
	case l.Candidate.Failed > 0:
		l.Verdict, l.Reason = validation.Fail, "B returned invalid responses under load."
	case l.Candidate.MedianP95US > l.LimitUS:
		l.Verdict, l.Reason = validation.Fail, "B exceeded the local latency limit."
	default:
		l.Verdict, l.Reason = validation.Pass, "All responses matched and B stayed within the local latency limit."
	}
}

func (l LoadComparison) writeMarkdown(b *strings.Builder) {
	fmt.Fprintf(b, "\n## Local HTTP load · %s\n\n%s\n\n%s\n", l.Verdict, l.Reason, l.Criteria)
	if l.Baseline == nil && l.Candidate == nil {
		return
	}
	b.WriteString("\n| Scenario | Valid | Invalid | Round p95 (µs) | Median p95 (µs) |\n|---|---|---|---|---|\n")
	for _, row := range []struct {
		name string
		s    *load.Summary
	}{{"baseline", l.Baseline}, {"candidate-b", l.Candidate}} {
		if row.s == nil {
			continue
		}
		fmt.Fprintf(b, "| %s | %d | %d |", row.name, row.s.Successful, row.s.Failed)
		if row.s.Failed != 0 {
			b.WriteString(" — | — |\n")
		} else {
			fmt.Fprintf(b, " %v | %d |\n", row.s.P95US, row.s.MedianP95US)
		}
	}
	if l.LimitUS != 0 {
		fmt.Fprintf(b, "\nB median p95 limit: %d µs.\n", l.LimitUS)
	}
}
