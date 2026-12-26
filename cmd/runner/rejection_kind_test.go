//go:build kind

package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/dispatch"
	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/proposal"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

// Run explicitly with make test-feedback-guards. Each fixture gets a fresh
// local Kind cluster. Only the suggestion after A's real failure is simulated.
func TestKindRejectedRevisions(t *testing.T) {
	t.Chdir("../..")
	for _, tc := range rejectedRevisions {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			opts := options{revise: func(cause proposal.Failure) (string, bool) {
				calls++
				return tc.response, cause == proposal.ReadOnlyTmp
			}}
			var out bytes.Buffer
			report, err := experiment(t.Context(), dispatch.NewID(), evidence.RunTimeout, opts, &out)
			t.Log(out.String())
			a, b := report.Scenarios[1], report.Scenarios[2]
			if err == nil || report.Failure != "" || report.Cleanup != evidence.Verified ||
				calls != 1 || report.Feedback == nil || !report.Feedback.Rejected ||
				report.Feedback.Trigger != string(proposal.ReadOnlyTmp) || report.Feedback.Revisions != 0 ||
				a.Verdict != validation.Fail || b.Verdict != validation.Inconclusive ||
				b.Manifest != evidence.Unknown || b.Kyverno != nil || b.Readiness != evidence.Unknown ||
				!strings.Contains(b.Reason, "Revision rejected") {
				t.Fatalf("expected a verified stop after A, run %s, error %v", report.RunID, err)
			}
			for _, name := range []string{"report.md", "evidence.json"} {
				data, err := os.ReadFile("reports/" + report.RunID + "/" + name)
				if err != nil || bytes.Contains(data, []byte(tc.response)) || bytes.Contains(data, []byte(`"PASS"`)) {
					t.Fatalf("unexpected evidence in %s", name)
				}
			}
		})
	}
}
