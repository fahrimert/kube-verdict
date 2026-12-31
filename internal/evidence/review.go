package evidence

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/fahrimert/kube-verdict/internal/validation"
)

// ReviewSource is captured from the local checkout before starting either run.
type ReviewSource struct {
	Commit string
	Diff   string
}

func (s ReviewSource) markdown(first, second Report) string {
	l, u, r := first.Load, first.Resources, second.Recovery
	return fmt.Sprintf(`# Review draft · Give the demo a writable /tmp under a read-only root

Source commit **%s** · Local review only

The original Deployment fails the read-only root policy. A passes the policy
but exits when it tries to write a temporary file. B mounts a 16 MiB
memory-backed emptyDir at /tmp. It passes Kyverno and serves all three
HTTP endpoints. Review the change from baseline to B below.

~~~diff
%s~~~

## Observations

| Local measurement | Baseline | B | B limit |
|---|---:|---:|---:|
| Valid responses | %d | %d | All |
| Median round p95 (µs) | %d | %d | %d |
| Server CPU (µs/request) | %.2f | %.2f | %.2f |
| Highest sampled RSS (KiB) | %d | %d | %d |
| Replacement Pod serving HTTP (ms) | %d | %d | %d |

- Runtime image %s
- Baseline Deployment JSON %s
- B Deployment JSON %s

This covers one synthetic workload and one Pod replacement per healthy
deployment. RSS samples can miss peaks and exclude volume memory.
No production rollout, cloud cost measurement or GitHub PR was performed.
Recheck the source and evidence before review with **make check-review RUN=%s**.

`, s.Commit, s.Diff, l.Baseline.Successful, l.Candidate.Successful,
		l.Baseline.MedianP95US, l.Candidate.MedianP95US, l.LimitUS,
		u.Baseline.CPUPerRequestUS, u.Candidate.CPUPerRequestUS, u.CPULimitUS,
		u.Baseline.MaxRSSKiB, u.Candidate.MaxRSSKiB, u.RSSLimitKiB,
		r.BaselineMS, r.CandidateMS, r.LimitMS,
		first.Scenarios[2].Image, first.Scenarios[0].Manifest, first.Scenarios[2].Manifest, first.RunID)
}

// CheckReview checks a named local draft without starting a sandbox or
// publishing anything. Require the same canonical bytes as the fresh run.
func CheckReview(id string, source ReviewSource) error {
	if !runID.MatchString(id) {
		return errors.New("expected the resource run ID, e.g. kv-0123456789ab")
	}
	dir := filepath.Join("reports", "full-"+id)
	raw, err := os.ReadFile(filepath.Join(dir, "verdict.json"))
	if err != nil {
		return err
	}
	var saved FullVerdict
	if json.Unmarshal(raw, &saved) != nil || saved.ResourceRun != id || !runID.MatchString(saved.RecoveryRun) ||
		saved.SourceCommit != source.Commit || saved.Verdict != validation.Pass {
		return errors.New("missing, invalid or stale review for this commit")
	}
	var pair [2]Report
	for i, run := range []string{id, saved.RecoveryRun} {
		data, err := os.ReadFile(filepath.Join("reports", run, "evidence.json"))
		if err != nil || json.Unmarshal(data, &pair[i]) != nil || pair[i].RunID != run {
			return errors.New("invalid source report")
		}
	}
	v, md, err := fullReport(pair[0], pair[1], &source)
	if err != nil || v != saved {
		return errors.New("review does not match the measured evidence")
	}
	want, err := json.MarshalIndent(v, "", "  ")
	if err != nil || !bytes.Equal(raw, append(want, '\n')) {
		return errors.New("combined verdict changed")
	}
	got, err := os.ReadFile(filepath.Join(dir, "report.md"))
	if err != nil || string(got) != md {
		return errors.New("review text or manifest diff changed")
	}
	return nil
}
