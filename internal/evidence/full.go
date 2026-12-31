package evidence

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/fahrimert/kube-verdict/internal/validation"
)

type FullVerdict struct {
	SourceCommit   string             `json:"source_commit,omitempty"`
	EvidenceDigest string             `json:"evidence_digest,omitempty"`
	Verdict        validation.Verdict `json:"verdict"`
	Reason         string             `json:"reason"`
	ResourceRun    string             `json:"resource_run"`
	RecoveryRun    string             `json:"recovery_run,omitempty"`
	Image          string             `json:"image_digest,omitempty"`
	Manifest       string             `json:"candidate_b_manifest_digest,omitempty"`
	Policy         validation.Verdict `json:"policy"`
	Function       validation.Verdict `json:"functionality"`
	Load           validation.Verdict `json:"load"`
	Resources      validation.Verdict `json:"resources"`
	Recovery       validation.Verdict `json:"recovery"`
}

func verifiedRun(r Report) bool {
	return runID.MatchString(r.RunID) && r.Cleanup == Verified && r.Failure == "" &&
		!r.SingleAttempt && r.Feedback == nil && r.Checks != "" && verifyDemo(r) == nil
}

// Only use fresh reports computed by this runner. Check the published files
// against those reports before linking them. Never import an old verdict.
func published(r Report) bool {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return false
	}
	for name, want := range map[string][]byte{"evidence.json": append(data, '\n'), "report.md": []byte(r.markdown())} {
		got, err := os.ReadFile(filepath.Join("reports", r.RunID, name))
		if err != nil || !bytes.Equal(got, want) {
			return false
		}
	}
	return true
}

func assessResources(r Report) FullVerdict {
	const unknown = validation.Inconclusive
	v := FullVerdict{ResourceRun: r.RunID, Verdict: unknown, Reason: "The first run could not be verified.",
		Policy: unknown, Function: unknown, Load: unknown, Resources: unknown, Recovery: "NOT_RUN"}
	if !verifiedRun(r) || r.Load == nil || r.Resources == nil || r.Recovery != nil || !published(r) {
		return v
	}
	b := r.Scenarios[2]
	v.Image, v.Manifest = b.Image, b.Manifest
	v.Policy, v.Function = validation.Pass, b.Verdict
	if b.Verdict == validation.Fail {
		v.Verdict, v.Reason = validation.Fail, b.Reason
		return v
	}
	l, c := r.Load, r.Resources
	v.Reason = "The load measurements were incomplete."
	if l.Baseline == nil || l.Candidate == nil || l.LimitUS <= 0 {
		return v
	}
	v.Load = l.Verdict
	if v.Load != validation.Pass {
		v.Verdict, v.Reason = v.Load, l.Reason
		return v
	}
	v.Reason = "The resource measurements were incomplete."
	if c.Baseline == nil || c.Candidate == nil || c.CPULimitUS <= 0 || c.RSSLimitKiB <= 0 {
		return v
	}
	v.Resources = c.Verdict
	if v.Resources != validation.Pass {
		v.Verdict, v.Reason = v.Resources, c.Reason
		return v
	}
	v.Reason = "A verified recovery run is still required."
	return v
}

// ReadyForRecovery prevents a disruptive test after a failed or incomplete first run.
func ReadyForRecovery(r Report) bool {
	return assessResources(r).Resources == validation.Pass
}

func combine(first, second Report) FullVerdict {
	v := assessResources(first)
	if second.RunID == "" {
		return v
	}
	v.RecoveryRun, v.Recovery = second.RunID, validation.Inconclusive
	if v.Resources != validation.Pass || !verifiedRun(second) || second.Load != nil || second.Resources != nil ||
		second.Recovery == nil || first.RunID == second.RunID || first.Checks != second.Checks || !published(second) {
		v.Verdict, v.Reason = validation.Inconclusive, "The two runs could not be verified."
		return v
	}
	for i, s := range first.Scenarios {
		other := second.Scenarios[i]
		if s.Image != other.Image || s.Manifest != other.Manifest {
			v.Reason = "The two runs used different images or manifests."
			return v
		}
	}
	b := second.Scenarios[2]
	if b.Verdict == validation.Fail {
		v.Function, v.Verdict, v.Reason = validation.Fail, validation.Fail, b.Reason
		return v
	}
	c, resilience := second.Recovery, second.Resilience
	second.CompareRecovery(c.BaselineMS, c.CandidateMS)
	if *c != *second.Recovery || resilience != second.Resilience {
		v.Reason = "Recovery evidence was inconsistent."
		return v
	}
	v.Recovery, v.Verdict, v.Reason = c.Verdict, c.Verdict, c.Reason
	if v.Verdict == validation.Pass {
		v.Reason = "B passed all five checks in two matching local runs with verified cleanup."
	}
	return v
}

func SaveFull(first, second Report, source *ReviewSource) (FullVerdict, string, error) {
	if !runID.MatchString(first.RunID) || (second.RunID != "" && !runID.MatchString(second.RunID)) {
		return FullVerdict{}, "", errors.New("invalid run ID")
	}
	v, md, err := fullReport(first, second, source)
	if err != nil {
		return v, "", err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return v, "", err
	}
	dir, err := publish("full-"+first.RunID, "verdict.json", data, md)
	return v, dir, err
}

func fullReport(first, second Report, source *ReviewSource) (FullVerdict, string, error) {
	v := combine(first, second)
	md := fmt.Sprintf("# KubeVerdict · candidate-b · %s\n\n%s\n\n", v.Verdict, v.Reason) +
		"| Check | Result |\n|---|---|\n" +
		fmt.Sprintf("| Filesystem policy | %s |\n| Ready and HTTP | %s |\n| HTTP load | %s |\n| Server CPU and RSS | %s |\n| Pod recovery | %s |\n\n",
			v.Policy, v.Function, v.Load, v.Resources, v.Recovery) +
		fmt.Sprintf("- [Load and resources · %s](../%s/report.md)\n", v.ResourceRun, v.ResourceRun)
	if v.RecoveryRun != "" {
		md += fmt.Sprintf("- [Pod recovery · %s](../%s/report.md)\n", v.RecoveryRun, v.RecoveryRun)
	}
	md += "\nA is the negative control and must fail on read-only /tmp. Only B is eligible for a combined PASS. Results cover this fixed local demo only.\n"
	if source != nil && v.Verdict == validation.Pass {
		if source.Commit == "" || source.Diff == "" || first.SourceCommit != source.Commit || second.SourceCommit != source.Commit {
			return v, "", errors.New("review sources do not match")
		}
		v.SourceCommit = source.Commit
		// Both reports have already been serialized and checked by combine.
		pair, err := json.Marshal([2]Report{first, second})
		if err != nil {
			return v, "", err
		}
		v.EvidenceDigest = fmt.Sprintf("sha256:%x", sha256.Sum256(pair))
		md = source.markdown(first, second) + md
	}
	return v, md, nil
}
