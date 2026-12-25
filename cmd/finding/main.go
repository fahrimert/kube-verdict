// Command finding evaluates one demo Deployment without a cluster.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/fahrimert/kube-verdict/internal/kyverno"
	"k8s.io/apimachinery/pkg/util/yaml"
)

func main() {
	stdin := flag.Bool("stdin", false, "check the exact Deployment JSON supplied by the sandbox")
	flag.Parse()
	var finding kyverno.Assessment
	var err error
	if *stdin {
		const limit = 1 << 20
		var data []byte
		data, err = io.ReadAll(io.LimitReader(os.Stdin, limit+1))
		if err == nil && len(data) > limit {
			err = errors.New("demo Deployment exceeds input limit")
		}
		if err == nil {
			finding, err = evaluate(context.Background(), data)
		}
	} else {
		finding, err = scan(context.Background(), "deploy/demo/baseline.yaml")
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(finding)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func scan(parent context.Context, path string) (kyverno.Assessment, error) {
	f, err := os.Open(path)
	if err != nil {
		return kyverno.Assessment{}, err
	}
	defer f.Close()
	manifest, err := prepare(f)
	if err != nil {
		return kyverno.Assessment{}, err
	}
	return evaluate(parent, manifest)
}

func evaluate(parent context.Context, manifest []byte) (kyverno.Assessment, error) {
	// Use one fixed policy, one in-memory resource and no ambient cluster.
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, ".tools/bin/kyverno", "apply", "config/kyverno/require-readonly-root.yaml",
		"--resource", "-", "--policy-report", "--output-format", "json")
	cmd.Env = []string{"KUBECONFIG=/dev/null", "HOME=/nonexistent"}
	cmd.Stdin = bytes.NewReader(manifest)
	output, err := cmd.Output()
	if ctx.Err() != nil {
		return kyverno.Assessment{}, ctx.Err()
	}
	var status *exec.ExitError
	if err != nil && (!errors.As(err, &status) || status.ExitCode() != 1) {
		return kyverno.Assessment{}, fmt.Errorf("run local Kyverno CLI: %w", err)
	}
	return kyverno.Normalize(manifest, output, cmd.ProcessState.ExitCode())
}

func prepare(input io.Reader) ([]byte, error) {
	reader := yaml.NewYAMLReader(bufio.NewReader(input))
	data, err := reader.Read()
	if err != nil {
		return nil, errors.New("expected a Deployment document")
	}
	if _, err := reader.Read(); err != io.EOF {
		return nil, errors.New("expected just one Deployment document")
	}
	var object map[string]any
	if err := yaml.UnmarshalStrict(data, &object); err != nil {
		return nil, errors.New("invalid demo YAML")
	}
	// Match the explicit namespace used by the Kind runner.
	meta, ok := object["metadata"].(map[string]any)
	if !ok {
		return nil, errors.New("missing Deployment metadata")
	}
	if _, exists := meta["namespace"]; !exists {
		meta["namespace"] = "kube-verdict-test"
	}
	return json.Marshal(object)
}
