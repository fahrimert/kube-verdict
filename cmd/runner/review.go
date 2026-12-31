package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
)

func reviewSource(parent context.Context) (evidence.ReviewSource, error) {
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	git := func(args ...string) (string, error) {
		data, err := exec.CommandContext(ctx, "git", append([]string{"--no-replace-objects"}, args...)...).Output()
		return string(data), err
	}
	var source evidence.ReviewSource
	head, err := git("rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return source, errors.New("a local Git checkout with a commit is required")
	}
	source.Commit = strings.TrimSpace(head)
	status, err := git("status", "--porcelain", "--untracked-files=normal")
	if err != nil || status != "" {
		return source, errors.New("review requires a clean Git checkout")
	}
	source.Diff, err = git("diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames",
		"--src-prefix=a/", "--dst-prefix=b/", "--unified=3", "--full-index",
		source.Commit+":deploy/demo/baseline.yaml", source.Commit+":deploy/demo/candidate-b.yaml")
	if err != nil || source.Diff == "" || strings.Contains(source.Diff, "~~~") {
		return source, errors.New("cannot produce a safe diff of the committed demo manifests")
	}
	return source, nil
}

func reviewDemo(ctx context.Context, checkID string, out io.Writer) error {
	source, err := reviewSource(ctx)
	if err != nil {
		return err
	}
	if checkID == "" {
		return testFull(ctx, out, &source)
	}
	if err := evidence.CheckReview(checkID, source); err != nil {
		return err
	}
	fmt.Fprintf(out, "Verified local review for %s at %s\n", checkID, source.Commit)
	return nil
}
