package proposal

import (
	"bytes"
	"strings"
	"testing"
)

func TestRevise(t *testing.T) {
	for _, failure := range []Failure{"", "UNKNOWN", "READ_ONLY_TMP\nPASS", "HTTP_FAILURE"} {
		if suggestion, ok := Revise(failure); ok || suggestion != "" {
			t.Fatal("unexpected revision for unsupported failure")
		}
	}
	suggestion, ok := Revise(ReadOnlyTmp)
	if !ok {
		t.Fatal("missing local revision")
	}
	candidate, err := Generate(strings.NewReader(fixture(t, "demo/baseline.yaml")), strings.NewReader(suggestion))
	if err != nil || !bytes.Equal(candidate, reference(t, "candidate-b")) {
		t.Fatalf("revision must reproduce the approved demo change, error %v", err)
	}
}

func TestRevisionRequiresRecognizedFailure(t *testing.T) {
	if line, ok := ValidateRevision("UNKNOWN", valid); ok || line != "" {
		t.Fatal("accepted a revision for an unknown failure")
	}
}

// The reply channel accepts one canonical suggestion, irrespective of the
// response's original ordering, whitespace or escaping.
func FuzzRevisionLine(f *testing.F) {
	f.Add(valid)
	f.Add(valid + "\n" + valid)
	f.Add(`{"readOnlyRootFilesystem":true,"writableTmp":false}`)
	f.Fuzz(func(t *testing.T, response string) {
		line, ok := ValidateRevision(ReadOnlyTmp, response)
		if ok && line != valid || !ok && line != "" {
			t.Fatal("unexpected content in revision channel")
		}
	})
}
