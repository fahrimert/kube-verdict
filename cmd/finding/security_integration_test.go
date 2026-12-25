//go:build integration

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
)

// Scan even rejected fixtures here to show the scope of the single Kyverno
// rule. The real runner stops at the allowlist and never submits these edits.
func TestDemoSecurityCases(t *testing.T) {
	t.Chdir("../..")
	var inputs bytes.Buffer
	for _, name := range []string{"baseline", "candidate-a", "candidate-b"} {
		f, err := os.Open("deploy/demo/" + name + ".yaml")
		if err != nil {
			t.Fatal(err)
		}
		data, err := prepare(f)
		f.Close()
		if err != nil {
			t.Fatal(err)
		}
		inputs.Write(data)
		inputs.WriteByte('\n')
	}

	for _, tc := range []struct {
		name, edit, policy string
		allowed, podOK     bool
	}{
		{"unchanged-b", ".", "pass", true, true},
		{"writable-root", `.[2].spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem = false`, "fail", false, false},
		{"missing-root-flag", `del(.[2].spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem)`, "fail", false, false},
		{"allow-escalation", `.[2].spec.template.spec.containers[0].securityContext.allowPrivilegeEscalation = true`, "pass", false, false},
		{"shared-capability", `.[].spec.template.spec.containers[0].securityContext.capabilities.add = ["NET_BIND_SERVICE"]`, "pass", false, false},
		{"override-user", `.[2].spec.template.spec.containers[0].securityContext.runAsUser = 0`, "pass", false, false},
		{"mount-token", `.[2].spec.template.spec.automountServiceAccountToken = true`, "pass", false, false},
		{"read-only-tmp", `.[2].spec.template.spec.containers[0].volumeMounts[0].readOnly = true`, "pass", false, false},
		{"unbounded-tmp", `del(.[2].spec.template.spec.volumes[0].emptyDir.sizeLimit)`, "pass", false, false},
		{"shared-group-change", `.[].spec.template.spec.securityContext.runAsGroup = 65531`, "pass", false, false},
		{"shared-seccomp-change", `.[].spec.template.spec.securityContext.seccompProfile.type = "Unconfined"`, "pass", false, false},
		{"unrelated-replica-change", `.[2].spec.replicas = 2`, "pass", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Use the runner's actual filters, including the Pod check on a
			// synthetic snapshot. A changed replica count is outside PodSpec.
			filter := `include "demo"; (` + tc.edit + `) | {
				allowed: allowed_manifests,
				podOK: (.[2].spec.template.spec | demo_pod("candidate-b")),
				candidate: .[2]
			}`
			cmd := exec.CommandContext(t.Context(), "jq", "-L", "test/sandbox", "-cs", filter)
			cmd.Stdin = bytes.NewReader(inputs.Bytes())
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var fixture struct {
				Allowed   *bool
				PodOK     *bool
				Candidate json.RawMessage
			}
			if err := json.Unmarshal(out, &fixture); err != nil {
				t.Fatal(err)
			}
			if fixture.Allowed == nil || fixture.PodOK == nil {
				t.Fatal("missing check result")
			}
			got, err := evaluate(t.Context(), fixture.Candidate)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("Kyverno=%s allowed=%t simulatedPodMatches=%t runtime=NOT_RUN", got.Result, *fixture.Allowed, *fixture.PodOK)
			if got.Result != tc.policy || *fixture.Allowed != tc.allowed || *fixture.PodOK != tc.podOK {
				t.Fatalf("want Kyverno=%s allowed=%t simulatedPodMatches=%t", tc.policy, tc.allowed, tc.podOK)
			}
		})
	}
}
