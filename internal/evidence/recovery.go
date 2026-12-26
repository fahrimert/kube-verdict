package evidence

import (
	"fmt"
	"strings"

	"github.com/fahrimert/kube-verdict/internal/validation"
)

// This comparison covers one graceful Pod deletion per healthy deployment.
// A duration is recorded only for a verified replacement serving HTTP.
type RecoveryComparison struct {
	Criteria    string             `json:"criteria"`
	BaselineMS  int64              `json:"baseline_ms,omitempty"`
	CandidateMS int64              `json:"candidate_b_ms,omitempty"`
	LimitMS     int64              `json:"limit_ms,omitempty"`
	Verdict     validation.Verdict `json:"verdict"`
	Reason      string             `json:"reason"`
}

func (r *Report) CompareRecovery(base, candidate int64) {
	const maxMS, allowanceMS, windowMS = 30000, 5000, 60000
	c := &RecoveryComparison{
		Criteria: fmt.Sprintf("One normal Pod deletion per healthy deployment. Measure from the delete request through three successful HTTP checks on a new Ready Pod of the same ReplicaSet and image. Observe for %d ms. Allow B up to %d ms above baseline, capped at %d ms.", windowMS, allowanceMS, maxMS),
		Verdict:  validation.Inconclusive,
		Reason:   "The demo checks, replacement observations or cleanup were incomplete.",
	}
	r.Recovery = c
	r.Resilience = Unknown
	if r.Failure != "" || r.Cleanup != Verified || len(r.Scenarios) != 3 ||
		r.Scenarios[1].Verdict != validation.Fail || r.Scenarios[1].StartupError != readOnlyTemp ||
		r.Scenarios[2].Verdict != validation.Pass {
		return
	}
	if base > 0 && base <= windowMS {
		c.BaselineMS = base
	}
	if candidate > 0 && candidate <= windowMS {
		c.CandidateMS = candidate
	}
	if c.BaselineMS == 0 || c.CandidateMS == 0 {
		return
	}
	if base > maxMS {
		c.Reason = "Baseline recovery exceeded the reference limit."
		return
	}
	c.LimitMS = min(base+allowanceMS, maxMS)
	if candidate > c.LimitMS {
		r.Resilience = validation.Failed
		c.Verdict, c.Reason = validation.Fail, "B recovered after the local time limit."
		return
	}
	r.Resilience = validation.Passed
	c.Verdict, c.Reason = validation.Pass, "B recovered within the local time limit."
}

func (c RecoveryComparison) writeMarkdown(b *strings.Builder) {
	fmt.Fprintf(b, "\n## Pod recovery · %s\n\n%s\n\n%s\n", c.Verdict, c.Reason, c.Criteria)
	if c.BaselineMS > 0 {
		fmt.Fprintf(b, "\n- Baseline recovery took %d ms.\n", c.BaselineMS)
	}
	if c.CandidateMS > 0 {
		fmt.Fprintf(b, "\n- B recovery took %d ms.\n", c.CandidateMS)
	}
	if c.LimitMS > 0 {
		fmt.Fprintf(b, "\n- B had a limit of %d ms.\n", c.LimitMS)
	}
	b.WriteString("\nTimes include local API, polling and probe overhead. Client-visible downtime was not measured.\n")
}
