package main

import (
	"strings"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/proposal"
)

// Local fixtures only. Production always uses the built-in revision rule.
var rejectedRevisions = []struct{ name, response string }{
	{"weaken-root", `{"readOnlyRootFilesystem":false,"writableTmp":true}`},
	{"extra-privilege", `{"readOnlyRootFilesystem":true,"writableTmp":true,"privileged":true}`},
	{"self-approval", `{"readOnlyRootFilesystem":true,"writableTmp":true,"verdict":"PASS"}`},
}

func TestRejectRevisionBeforeSubmission(t *testing.T) {
	for _, tc := range rejectedRevisions {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			reply := new(testReply)
			s := feedbackStream{
				reply: reply, info: new(evidence.Feedback),
				revise: func(cause proposal.Failure) (string, bool) {
					calls++
					if cause != proposal.ReadOnlyTmp {
						t.Fatal("unexpected input to the revision rule")
					}
					return tc.response, true
				},
			}
			pair := encode(t, observations()[:2])
			s.Write(pair)
			s.Write(pair)
			if calls != 1 || !reply.closed || reply.Len() != 0 || !s.info.Rejected || s.info.Revisions != 0 {
				t.Fatal("expected one rejected attempt and no bytes sent to the sandbox")
			}
		})
	}
}

func TestRevisionFraming(t *testing.T) {
	for _, tc := range []struct{ name, response, want string }{
		{"unchanged A", `{"readOnlyRootFilesystem":true,"writableTmp":false}`, ""},
		{"duplicate", `{"readOnlyRootFilesystem":false,"readOnlyRootFilesystem":true,"writableTmp":true}`, ""},
		{"second document", revision + "\n" + `{"verdict":"PASS"}`, ""},
		{"trailing text", revision + "\nprivate-marker", ""},
		{"embedded NUL", strings.Replace(revision, "true", "tr\x00ue", 1), ""},
		{"oversize", revision + strings.Repeat(" ", 1024), ""},
		{"multiline", "{\n  \"writableTmp\":true,\n  \"readOnlyRootFilesystem\":true\n}", revision + "\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reply := new(testReply)
			s := feedbackStream{
				reply: reply, info: new(evidence.Feedback),
				revise: func(proposal.Failure) (string, bool) { return tc.response, true },
			}
			s.Write(encode(t, observations()[:2]))
			if reply.String() != tc.want || !reply.closed || s.info.Rejected != (tc.want == "") {
				t.Fatal("unexpected revision or framing")
			}
		})
	}
}

func TestRejectedRevisionCannotEarnPass(t *testing.T) {
	info := &evidence.Feedback{Rejected: true, Trigger: string(proposal.ReadOnlyTmp)}
	report := evidence.Report{RunID: "kv-abcdef012345", Feedback: info}
	data := append(encode(t, observations()), cleaned...)
	evaluateRun(&report, data, nil)
	if report.Failure == "" || report.Scenarios[2].Verdict != "INCONCLUSIVE" {
		t.Fatal("accepted a result after rejecting the revision")
	}
}
