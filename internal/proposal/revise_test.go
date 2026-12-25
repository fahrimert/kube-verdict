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
