package evidence

import (
	"fmt"
	"slices"
	"strings"

	"github.com/fahrimert/kube-verdict/internal/load"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

const measuredRequests = load.Requests * load.Rounds

type ProcessUsage struct {
	RoundCPUUS      []int64 `json:"round_cpu_us"`
	RoundRSSKiB     []int64 `json:"round_rss_kib"`
	CPUUS           int64   `json:"total_cpu_us"`
	CPUPerRequestUS float64 `json:"cpu_per_request_us"`
	MaxRSSKiB       int64   `json:"max_sampled_rss_kib"`
}

type ResourceComparison struct {
	Criteria    string             `json:"criteria"`
	Baseline    *ProcessUsage      `json:"baseline,omitempty"`
	Candidate   *ProcessUsage      `json:"candidate_b,omitempty"`
	CPULimitUS  float64            `json:"cpu_per_request_limit_us,omitempty"`
	RSSLimitKiB int64              `json:"rss_limit_kib,omitempty"`
	Verdict     validation.Verdict `json:"verdict"`
	Reason      string             `json:"reason"`
}

// The first cumulative counter closes warmup. Only round-end RSS values
// participate in the comparison. The client is a separate process.
func processUsage(s *load.Samples) *ProcessUsage {
	if s == nil || len(s.Resources) != load.Rounds+1 {
		return nil
	}
	var out ProcessUsage
	for i, current := range s.Resources {
		if current.CPUUS <= 0 || current.RSSKiB <= 0 || current.RSSKiB > 64*1024 {
			return nil
		}
		if i == 0 {
			continue
		}
		delta := current.CPUUS - s.Resources[i-1].CPUUS
		// A server limited to 100m CPU cannot consume more than the
		// entire wall-clock budget on one core during this measurement.
		if delta <= 0 || delta > load.Timeout.Microseconds()-out.CPUUS {
			return nil
		}
		out.RoundCPUUS = append(out.RoundCPUUS, delta)
		out.RoundRSSKiB = append(out.RoundRSSKiB, current.RSSKiB)
		out.CPUUS += delta
	}
	out.CPUPerRequestUS = float64(out.CPUUS) / measuredRequests
	out.MaxRSSKiB = slices.Max(out.RoundRSSKiB)
	return &out
}

// CompareResources requires a validated HTTP workload from the same run.
// The resource verdict is independent of any monetary cost estimate.
func (r *Report) CompareResources(base, candidate *load.Samples) {
	c := &ResourceComparison{
		Criteria: fmt.Sprintf("Server process only. Mean CPU time over %d measured requests may rise by 25%% or 100 µs/request, whichever is larger. Maximum round-end RSS may rise by 20%% or 2048 KiB, whichever is larger.", measuredRequests),
		Verdict:  validation.Inconclusive,
		Reason:   "A verified successful load comparison is required.",
	}
	r.Resources = c
	if r.Failure != "" || r.Cleanup != Verified || r.Load == nil || r.Load.Verdict != validation.Pass {
		return
	}
	c.Baseline, c.Candidate = processUsage(base), processUsage(candidate)
	a, b := c.Baseline, c.Candidate
	if a == nil || b == nil {
		c.Reason = "Missing or inconsistent server CPU or memory samples."
		return
	}
	// Compare integer totals before rounding the per-request values for display.
	totalLimit := a.CPUUS + max(a.CPUUS/4, 100*measuredRequests)
	c.CPULimitUS = float64(totalLimit) / measuredRequests
	c.RSSLimitKiB = a.MaxRSSKiB + max(a.MaxRSSKiB/5, 2048)
	var exceeded []string
	if b.CPUUS > totalLimit {
		exceeded = append(exceeded, "CPU time per request")
	}
	if b.MaxRSSKiB > c.RSSLimitKiB {
		exceeded = append(exceeded, "sampled RSS")
	}
	if len(exceeded) > 0 {
		c.Verdict, c.Reason = validation.Fail, "B exceeded the local limit for "+strings.Join(exceeded, " and ")+"."
		return
	}
	c.Verdict, c.Reason = validation.Pass, "B stayed within both server resource limits."
}

func (c ResourceComparison) writeMarkdown(b *strings.Builder) {
	fmt.Fprintf(b, "\n## Server resources · %s\n\n%s\n\n%s\n", c.Verdict, c.Reason, c.Criteria)
	if c.Baseline == nil && c.Candidate == nil {
		return
	}
	b.WriteString("\n| Scenario | CPU per round (µs) | CPU per request (µs) | RSS per round (KiB) | Max sampled RSS (KiB) |\n|---|---|---|---|---|\n")
	for _, row := range []struct {
		name  string
		usage *ProcessUsage
	}{{"baseline", c.Baseline}, {"candidate-b", c.Candidate}} {
		if u := row.usage; u != nil {
			fmt.Fprintf(b, "| %s | %v | %.2f | %v | %d |\n", row.name, u.RoundCPUUS, u.CPUPerRequestUS, u.RoundRSSKiB, u.MaxRSSKiB)
		}
	}
	if c.RSSLimitKiB > 0 {
		fmt.Fprintf(b, "\nB limits are %.2f µs/request and %d KiB sampled RSS.\n", c.CPULimitUS, c.RSSLimitKiB)
	}
	b.WriteString("\nServer work includes readiness probes and sampling overhead. RSS snapshots can miss peaks and exclude separately charged volume memory. Cost was not measured.\n")
}
