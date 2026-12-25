package kyverno

import (
	"encoding/json"
	"strings"
	"testing"
)

const deployment = `{
  "apiVersion":"apps/v1","kind":"Deployment",
  "metadata":{"namespace":"kube-verdict-test","name":"demo"},
  "spec":{"template":{"spec":{"containers":[{"name":"demo","image":"kube-verdict-demo:local",
    "securityContext":{"readOnlyRootFilesystem":false}}]}}}
}`

const failure = `{
  "apiVersion":"openreports.io/v1alpha1","kind":"ClusterReport",
  "summary":{"pass":0,"fail":1,"error":0,"warn":0,"skip":0},
  "results":[{"source":"KyvernoValidatingPolicy","policy":"kv-require-readonly-root",
    "rule":"validation","scored":true,"result":"fail","message":"untrusted text",
    "resources":[{"apiVersion":"apps/v1","kind":"Deployment","name":"demo","namespace":"kube-verdict-test"}]}]
}`

func TestFinding(t *testing.T) {
	got, err := Normalize([]byte(deployment), []byte(failure), 1)
	if err != nil || got.Source != "kyverno" || got.Result != "fail" || got.Policy != policy ||
		got.Target != (Target{"apps/v1", "Deployment", "kube-verdict-test", "demo"}) ||
		got.Container != "demo" || !strings.HasSuffix(got.Field, ".readOnlyRootFilesystem") ||
		!strings.HasPrefix(got.ManifestDigest, "sha256:") {
		t.Fatalf("unexpected assessment: %+v, %v", got, err)
	}
	data, err := json.Marshal(got)
	if err != nil || strings.Contains(string(data), "untrusted") {
		t.Fatal("unexpected output in normalized finding")
	}
}

func TestRejectUnexpectedReport(t *testing.T) {
	for name, change := range map[string][2]string{
		"api":                 {"openreports.io/v1alpha1", "wrong/v1"},
		"report kind":         {"ClusterReport", "PolicyReport"},
		"source":              {"KyvernoValidatingPolicy", "another-scanner"},
		"policy":              {policy, "other-policy"},
		"rule":                {"validation", "other-rule"},
		"unscored":            {"true", "false"},
		"namespace":           {namespace, "default"},
		"kind":                {"Deployment", "Pod"},
		"api group":           {"apps/v1", "other/v1"},
		"name":                {`"demo"`, `"other"`},
		"multiple targets":    {`"resources":[`, `"resources":[{},`},
		"multiple results":    {`"results":[`, `"results":[{},`},
		"duplicate key":       {`"result":"fail"`, `"result":"pass","result":"fail"`},
		"conflicting summary": {`"error":0`, `"error":1`},
		"wrong count":         {`"fail":1`, `"fail":0`},
		"skip":                {`"result":"fail"`, `"result":"skip"`},
		"error":               {`"result":"fail"`, `"result":"error"`},
		"warning":             {`"result":"fail"`, `"result":"warn"`},
	} {
		t.Run(name, func(t *testing.T) {
			data := strings.Replace(failure, change[0], change[1], 1)
			reject(t, deployment, data, 1)
		})
	}
	reject(t, deployment, failure, 0)
	reject(t, deployment, failure, 2)
	reject(t, deployment, failure+failure, 1)
	reject(t, deployment, "", 1)
}

func TestRejectUnrelatedManifest(t *testing.T) {
	for _, change := range [][2]string{
		{namespace, "foreign"}, {"Deployment", "DaemonSet"}, {"demo", "other"},
		{"false", "true"}, {"kube-verdict-demo:local", "other:local"},
		{`"containers":[`, `"containers":[{},`},
	} {
		reject(t, strings.Replace(deployment, change[0], change[1], 1), failure, 1)
	}
}

func reject(t *testing.T, manifest, output string, exit int) {
	t.Helper()
	got, err := Normalize([]byte(manifest), []byte(output), exit)
	if err == nil || got != (Assessment{}) || strings.Contains(err.Error(), "untrusted") {
		t.Fatalf("expected rejection, got %+v, %v", got, err)
	}
}
