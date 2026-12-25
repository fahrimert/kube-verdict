// Package kyverno reads the single-policy OpenReports output of the local CLI.
package kyverno

import (
	"crypto/sha256"
	"errors"
	"fmt"

	appsv1 "k8s.io/api/apps/v1"
	kjson "sigs.k8s.io/json"
)

const (
	policy    = "kv-require-readonly-root"
	namespace = "kube-verdict-test"
)

type Target struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
}

// Assessment describes a static policy check. It conveys no runtime verdict.
type Assessment struct {
	Source         string `json:"source"`
	Policy         string `json:"policy"`
	Target         Target `json:"target"`
	Container      string `json:"container"`
	Field          string `json:"field"`
	ManifestDigest string `json:"manifest_digest"`
	Result         string `json:"policy_result"`
}

// Expected describes the exact normalized record for a demo manifest.
// Compare it to the scanner output before accepting a sandbox observation.
func Expected(digest, result string) Assessment {
	return Assessment{
		Source: "kyverno", Policy: policy, Target: Target{"apps/v1", "Deployment", namespace, "demo"}, Container: "demo",
		Field:          "spec.template.spec.containers[0].securityContext.readOnlyRootFilesystem",
		ManifestDigest: digest, Result: result,
	}
}

type report struct {
	APIVersion string         `json:"apiVersion"`
	Kind       string         `json:"kind"`
	Summary    map[string]int `json:"summary"`
	Results    []struct {
		Source    string   `json:"source"`
		Policy    string   `json:"policy"`
		Rule      string   `json:"rule"`
		Result    string   `json:"result"`
		Scored    bool     `json:"scored"`
		Resources []Target `json:"resources"`
	} `json:"results"`
}

// Normalize checks a report against the same JSON bytes sent to the CLI.
// A CLI exit code of 1 alone cannot distinguish a violation from an error.
func Normalize(manifest, output []byte, exit int) (Assessment, error) {
	var d appsv1.Deployment
	if strict, err := kjson.UnmarshalStrict(manifest, &d); err != nil || len(strict) != 0 {
		return Assessment{}, errors.New("invalid Deployment manifest")
	}
	target := Target{d.APIVersion, d.Kind, d.Namespace, d.Name}
	pod := d.Spec.Template.Spec
	if target != (Target{"apps/v1", "Deployment", namespace, "demo"}) ||
		len(pod.Containers) != 1 || len(pod.InitContainers) != 0 || len(pod.EphemeralContainers) != 0 ||
		pod.Containers[0].Name != "demo" || pod.Containers[0].Image != "kube-verdict-demo:local" {
		return Assessment{}, errors.New("expected the single-container demo Deployment")
	}
	var r report
	if strict, err := kjson.UnmarshalStrict(output, &r, kjson.DisallowDuplicateFields); err != nil || len(strict) != 0 ||
		r.APIVersion != "openreports.io/v1alpha1" || r.Kind != "ClusterReport" || len(r.Results) != 1 {
		return Assessment{}, errors.New("expected a single Kyverno CLI result")
	}
	result := r.Results[0]
	if result.Source != "KyvernoValidatingPolicy" || result.Policy != policy || result.Rule != "validation" ||
		!result.Scored || len(result.Resources) != 1 || result.Resources[0] != target {
		return Assessment{}, errors.New("unexpected policy or target in Kyverno report")
	}
	// The three demo manifests share an identity. Cross-check the actual
	// field too, so a baseline violation cannot be used for a fixed manifest.
	expected, code := "fail", 1
	sc := pod.Containers[0].SecurityContext
	if sc != nil && sc.ReadOnlyRootFilesystem != nil && *sc.ReadOnlyRootFilesystem {
		expected, code = "pass", 0
	}
	if result.Result != expected || exit != code || r.Summary[expected] != 1 {
		return Assessment{}, errors.New("Kyverno result, Deployment and exit code disagree")
	}
	for key, count := range r.Summary {
		if key != expected && count != 0 {
			return Assessment{}, errors.New("conflicting Kyverno report summary")
		}
	}
	return Expected(fmt.Sprintf("sha256:%x", sha256.Sum256(manifest)), result.Result), nil
}
