package main

import (
	"os"
	"strings"
	"testing"
)

func TestPrepareRejectsAmbiguousManifest(t *testing.T) {
	for _, data := range []string{"", "kind: Deployment", "metadata: {name: a, name: b}", "metadata: {}\n---\nmetadata: {}"} {
		if _, err := prepare(strings.NewReader(data)); err == nil {
			t.Errorf("accepted %q", data)
		}
	}
}

func TestCLIFailureIsNotAViolation(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.MkdirAll(".tools/bin", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("demo.yaml", []byte("metadata: {name: demo}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, code := range []string{"1", "2"} {
		if err := os.WriteFile(".tools/bin/kyverno", []byte("#!/bin/sh\necho sensitive-content\nexit "+code+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		got, err := scan(t.Context(), "demo.yaml")
		if err == nil || got.Result != "" || strings.Contains(err.Error(), "sensitive-content") {
			t.Fatalf("unsafe CLI error handling: %+v, %v", got, err)
		}
	}
}
