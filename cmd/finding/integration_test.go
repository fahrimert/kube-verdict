//go:build integration

package main

import (
	"testing"
)

func TestDemoWithKyverno(t *testing.T) {
	t.Chdir("../..")
	t.Setenv("KUBECONFIG", "/unrelated/config")
	digests := make(map[string]bool)
	for _, tc := range []struct{ scenario, want string }{
		{"baseline", "fail"},
		{"candidate-a", "pass"},
		{"candidate-b", "pass"},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			got, err := scan(t.Context(), "deploy/demo/"+tc.scenario+".yaml")
			if err != nil {
				t.Fatal(err)
			}
			if got.Result != tc.want || got.Target.Namespace != "kube-verdict-test" ||
				got.Target.Name != "demo" || got.ManifestDigest == "" || digests[got.ManifestDigest] {
				t.Fatalf("unexpected assessment: %+v", got)
			}
			digests[got.ManifestDigest] = true
			t.Logf("%s %s/%s policy=%s result=%s", tc.scenario, got.Target.Namespace, got.Target.Name, got.Policy, got.Result)
		})
	}
}
