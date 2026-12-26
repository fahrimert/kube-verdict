package main

import (
	"bytes"
	"io"
	"os/exec"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/proposal"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

type revisionRule func(proposal.Failure) (string, bool)

// Keep all observations for the ordinary post-cleanup verdict. After the
// first two lines, send at most one suggestion over the sandbox's stdin.
type feedbackStream struct {
	data   bytes.Buffer
	reply  io.WriteCloser
	info   *evidence.Feedback
	revise revisionRule
}

func (s *feedbackStream) Write(p []byte) (int, error) {
	n, err := s.data.Write(p)
	if s.reply == nil || bytes.Count(s.data.Bytes(), []byte{'\n'}) < 2 {
		return n, err
	}
	reply := s.reply
	s.reply = nil
	defer reply.Close()
	var pair [2]record
	if readObservations(s.data.Bytes(), pair[:]) != nil ||
		compare(pair[0], pair[1]).Verdict != validation.Fail || !pair[1].observation().ReadOnlyTempError {
		return n, nil
	}
	const cause = proposal.ReadOnlyTmp
	response, ok := s.revise(cause)
	if !ok {
		return n, nil
	}
	s.info.Trigger = string(cause)
	revision, valid := proposal.ValidateRevision(cause, response)
	if !valid {
		s.info.Rejected = true
		return n, nil
	}
	if _, err := io.WriteString(reply, revision+"\n"); err != nil {
		return n, err
	}
	s.info.Revisions = 1
	return n, nil
}

func runFeedback(cmd *exec.Cmd, info *evidence.Feedback, revise revisionRule) ([]byte, error) {
	cmd.Args = append(cmd.Args, "feedback")
	reply, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stream := &feedbackStream{reply: reply, info: info, revise: revise}
	cmd.Stdout = stream
	err = cmd.Run()
	return stream.data.Bytes(), err
}
