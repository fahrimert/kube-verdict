package demo

import (
	"errors"
	"os"
	"testing"
)

func TestTempFileCleanupAfterFailure(t *testing.T) {
	dir := t.TempDir()
	failure := errors.New("probe interrupted")
	var file *os.File
	err := withTempFile(dir, func(f *os.File) error {
		file = f
		if err := writePayload(f); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatalf("expected original probe error, got %v", err)
	}
	if _, err := file.Stat(); !errors.Is(err, os.ErrClosed) {
		t.Errorf("expected closed file, got %v", err)
	}
	if _, err := os.Lstat(file.Name()); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("expected probe file to be removed, got %v", err)
	}
}

func TestTempFileReportsProbeAndCleanupErrors(t *testing.T) {
	failure := errors.New("probe interrupted")
	err := withTempFile(t.TempDir(), func(f *os.File) error {
		if err := os.Remove(f.Name()); err != nil {
			t.Fatal(err)
		}
		return failure
	})
	if !errors.Is(err, failure) || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected both probe and cleanup errors, got %v", err)
	}
}

func TestTempFilePreservesReplacement(t *testing.T) {
	var path string
	err := withTempFile(t.TempDir(), func(f *os.File) error {
		path = f.Name()
		// Simulate another process reusing the name before cleanup.
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("replacement"), 0600); err != nil {
			t.Fatal(err)
		}
		return nil
	})
	if err == nil {
		t.Error("expected cleanup to report a changed file")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "replacement" {
		t.Fatalf("replacement file was not preserved: data=%q err=%v", data, err)
	}
}
