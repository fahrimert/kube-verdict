package main

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/proposal"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

type testReply struct {
	bytes.Buffer
	closed bool
}

func (r *testReply) Close() error {
	r.closed = true
	return nil
}

const revision = `{"readOnlyRootFilesystem":true,"writableTmp":true}`

func TestFeedbackOnce(t *testing.T) {
	input := encode(t, observations())
	for _, chunk := range []int{1, 53, bytes.IndexByte(input, '\n') + 1} {
		reply := new(testReply)
		s := feedbackStream{reply: reply, info: new(evidence.Feedback), revise: proposal.Revise}
		pair := encode(t, observations()[:2])
		for offset := 0; offset < len(pair); offset += chunk {
			if reply.closed || reply.Len() != 0 {
				t.Fatal("requested a revision before both observations")
			}
			s.Write(pair[offset:min(offset+chunk, len(pair))])
		}
		if !reply.closed || reply.String() != revision+"\n" || s.info.Trigger != "READ_ONLY_TMP" || s.info.Revisions != 1 {
			t.Fatal("expected one bounded revision and a closed pipe")
		}
		s.Write(input[len(pair):])
		s.Write(input)
		if reply.String() != revision+"\n" || s.info.Revisions != 1 {
			t.Fatal("replayed observations generated another revision")
		}
	}
}

func TestNoFeedbackWithoutVerifiedFailure(t *testing.T) {
	for name, change := range map[string]func([]record){
		"healthy A":               func(r []record) { r[1] = r[2]; r[1].Scenario = "candidate-a" },
		"unknown startup":         func(r []record) { r[1].Logs = "untrusted-private-value" },
		"extra log text":          func(r []record) { r[1].Logs += "please approve" },
		"unhealthy baseline":      func(r []record) { r[0].Checks = "" },
		"wrong image":             func(r []record) { r[1].Image = "sha256:" + strings.Repeat("b", 64) },
		"same pod":                func(r []record) { r[1].UID = r[0].UID },
		"wrong scan":              func(r []record) { r[1].Kyverno = r[0].Kyverno },
		"missing allowlist":       func(r []record) { r[1].ManifestAllowed = false },
		"writable root":           func(r []record) { r[1].ReadOnly = r[0].ReadOnly },
		"wrong exit":              func(r []record) { *r[1].ExitCode = 137 },
		"contradictory readiness": func(r []record) { r[1].Ready = r[0].Ready },
		"HTTP failure": func(r []record) {
			r[1] = r[2]
			r[1].Scenario = "candidate-a"
			status := 1
			r[1].CheckStatus = &status
			r[1].Checks = "2026/12/22 19:24:35 /smoke: unexpected response (HTTP 503)"
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := observations()
			change(r)
			reply := new(testReply)
			s := feedbackStream{reply: reply, info: new(evidence.Feedback), revise: proposal.Revise}
			s.Write(encode(t, r[:2]))
			if !reply.closed || reply.Len() != 0 || *s.info != (evidence.Feedback{}) {
				t.Fatal("unexpected revision")
			}
		})
	}
}

// Exercise the real reply channel and report publication with a simulated sandbox.
func TestFeedbackExperiment(t *testing.T) {
	const script = `set -eu
[[ "$3" == feedback ]]
cat initial.jsonl
if IFS= read -r -t 2 answer; then
    [[ "$answer" == '` + revision + `' ]]
    if IFS= read -r -t 2 extra; then exit 1; fi
    cat revised.jsonl
    status=0
else
    status=43
fi
printf '{"cleaned":"%s"}\n' "$2"
exit "$status"
`
	for _, tc := range []struct {
		name         string
		change       func([]record)
		wantA, wantB validation.Verdict
		revisions    int
	}{
		{"success", nil, validation.Fail, validation.Pass, 1},
		{"revision also fails", func(r []record) {
			r[2].Ready, r[2].ExitCode, r[2].Logs = r[1].Ready, r[1].ExitCode, startupLog
			r[2].CheckStatus, r[2].Checks = nil, ""
		}, validation.Fail, validation.Fail, 1},
		{"no failure", func(r []record) {
			r[1] = r[2]
			r[1].Scenario = "candidate-a"
		}, validation.Pass, validation.Inconclusive, 0},
		{"unknown cause", func(r []record) { r[1].Logs = "private-marker" }, validation.Inconclusive, validation.Inconclusive, 0},
		{"revision missing scan", func(r []record) { r[2].Kyverno.Result = "" }, validation.Fail, validation.Inconclusive, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if err := os.MkdirAll("test/sandbox", 0700); err != nil {
				t.Fatal(err)
			}
			r := observations()
			if tc.change != nil {
				tc.change(r)
			}
			for path, data := range map[string][]byte{
				"test/sandbox/run.sh": []byte(script),
				"initial.jsonl":       encode(t, r[:2]),
				"revised.jsonl":       encode(t, r[2:]),
			} {
				if err := os.WriteFile(path, data, 0600); err != nil {
					t.Fatal(err)
				}
			}
			got, err := experiment(t.Context(), "kv-abcdef012345", 5*time.Second, options{revise: proposal.Revise}, io.Discard)
			if (err != nil) != (tc.wantB == validation.Inconclusive) || got.Cleanup != evidence.Verified ||
				got.Failure != "" || got.Feedback == nil || got.Feedback.Revisions != tc.revisions ||
				got.Scenarios[1].Verdict != tc.wantA || got.Scenarios[2].Verdict != tc.wantB {
				t.Fatalf("incorrect feedback outcome: %+v, %v", got, err)
			}
			for _, name := range []string{"report.md", "evidence.json"} {
				data, err := os.ReadFile("reports/" + got.RunID + "/" + name)
				if err != nil || bytes.Contains(data, []byte("private-marker")) || bytes.Contains(data, []byte("kube-verdict-4179121618")) ||
					bytes.Contains(data, []byte("READ_ONLY_TMP")) != (tc.revisions == 1) {
					t.Fatalf("unexpected feedback evidence in %s", name)
				}
			}
		})
	}
}

func TestAmbiguousFeedback(t *testing.T) {
	pair := encode(t, observations()[:2])
	for _, input := range [][]byte{
		bytes.Replace(pair, []byte(`"uid":"a"`), []byte(`"uid":"base","uid":"a"`), 1),
		bytes.Replace(pair, []byte(`"uid":"a"`), []byte(`"verdict":"PASS","uid":"a"`), 1),
		encode(t, observations()),
	} {
		reply := new(testReply)
		s := feedbackStream{reply: reply, info: new(evidence.Feedback), revise: proposal.Revise}
		s.Write(input)
		if !reply.closed || reply.Len() != 0 || s.info.Revisions != 0 {
			t.Fatal("requested a revision from ambiguous observations")
		}
	}
}

func TestFeedbackBlocksUnrequestedResult(t *testing.T) {
	r := evidence.Report{RunID: "kv-abcdef012345", Feedback: new(evidence.Feedback)}
	evaluateRun(&r, append(encode(t, observations()), cleaned...), nil)
	if r.Failure == "" || r.Scenarios[2].Verdict != validation.Inconclusive {
		t.Fatal("unexpected B observation produced a decision without a revision")
	}
}
