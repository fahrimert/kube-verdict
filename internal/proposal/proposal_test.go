package proposal

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/fahrimert/kube-verdict/internal/manifest"
)

func fixture(t testing.TB, path string) string {
	t.Helper()
	data, err := os.ReadFile("../../deploy/" + path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func reference(t testing.TB, name string) []byte {
	t.Helper()
	doc, err := manifest.ReadDemo(strings.NewReader(fixture(t, "demo/"+name+".yaml")))
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestReproduceDemo(t *testing.T) {
	base := fixture(t, "demo/baseline.yaml")
	for _, name := range []string{"candidate-a", "candidate-b"} {
		t.Run(name, func(t *testing.T) {
			suggestion := fixture(t, "proposals/"+name+".json")
			want := reference(t, name)
			for _, input := range []string{suggestion, suggestion + strings.Repeat(" ", maxBytes-len(suggestion))} {
				got, err := Generate(strings.NewReader(base), strings.NewReader(input))
				if err != nil || !bytes.Equal(got, want) {
					t.Fatalf("generated Deployment differs from %s, error %v", name, err)
				}
			}
		})
	}
}

const valid = `{"readOnlyRootFilesystem":true,"writableTmp":true}`

func FuzzOnlyKnownCandidates(f *testing.F) {
	base := fixture(f, "demo/baseline.yaml")
	a, b := reference(f, "candidate-a"), reference(f, "candidate-b")
	f.Add(fixture(f, "proposals/candidate-a.json"))
	f.Add(fixture(f, "proposals/candidate-b.json"))
	f.Add(`{"verdict":"PASS"}`)
	f.Fuzz(func(t *testing.T, input string) {
		out, err := Generate(strings.NewReader(base), strings.NewReader(input))
		if err != nil {
			if len(out) != 0 {
				t.Fatal("rejected proposal produced output")
			}
			return
		}
		if !bytes.Equal(out, a) && !bytes.Equal(out, b) {
			t.Fatal("generated an unexpected candidate")
		}
	})
}

func TestRejectProposal(t *testing.T) {
	base := fixture(t, "demo/baseline.yaml")
	extra := valid[:len(valid)-1] + ","
	for _, tc := range []struct{ name, input string }{
		{"empty", ""},
		{"missing root", `{"writableTmp":true}`},
		{"missing tmp", `{"readOnlyRootFilesystem":true}`},
		{"weaken rule", `{"readOnlyRootFilesystem":false,"writableTmp":true}`},
		{"null", `{"readOnlyRootFilesystem":true,"writableTmp":null}`},
		{"wrong type", `{"readOnlyRootFilesystem":true,"writableTmp":"false"}`},
		{"wrong case", `{"readOnlyRootFilesystem":true,"WritableTmp":true}`},
		{"duplicate", `{"readOnlyRootFilesystem":false,"readOnlyRootFilesystem":true,"writableTmp":false}`},
		{"escaped duplicate", `{"readOnlyRootFilesystem":true,"writableTmp":true,"writable\u0054mp":false}`},
		{"multiple documents", valid + "\n" + valid},
		{"array", "[" + valid + "]"},
		{"trailing prose", valid + " accepted"},
		{"oversize", valid + strings.Repeat(" ", maxBytes+1-len(valid))},
		{"verdict", extra + `"verdict":"PASS"}`},
		{"shell", extra + `"command":["private-marker"]}`},
		{"extra permission", extra + `"privileged":true}`},
		{"custom volume", extra + `"mountPath":"/unexpected"}`},
		{"unknown field", extra + `"private-marker":null}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := Generate(strings.NewReader(base), strings.NewReader(tc.input))
			if err == nil || len(out) != 0 || strings.Contains(err.Error(), "private-marker") {
				t.Fatal("expected rejection without output or input disclosure")
			}
		})
	}
}

func TestRejectUnexpectedBaseline(t *testing.T) {
	base := fixture(t, "demo/baseline.yaml")
	for _, input := range []string{
		base + "\n---\n" + base,
		strings.Replace(base, "name: demo", "name: other", 1),
		strings.Replace(base, "name: demo", "namespace: other\n  name: demo", 1),
		strings.Replace(base, "kube-verdict-demo:local", "other", 1),
		strings.Replace(base, "containers:", "containers:\n        - name: extra", 1),
		strings.Replace(base, "containers:", "volumes: []\n      containers:", 1),
		fixture(t, "demo/candidate-a.yaml"),
		fixture(t, "demo/candidate-b.yaml"),
	} {
		if out, err := Generate(strings.NewReader(input), strings.NewReader(valid)); err == nil || len(out) != 0 {
			t.Fatal("accepted an unexpected baseline")
		}
	}
}
