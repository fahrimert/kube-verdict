package demo

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestRoutes(t *testing.T) {
	dir := t.TempDir()
	handler, err := NewHandler(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{"GET", "/healthz", http.StatusOK},
		{"GET", "/readyz", http.StatusOK},
		{"GET", "/smoke", http.StatusOK},
		{"GET", "/unknown", http.StatusNotFound},
		{"POST", "/healthz", http.StatusMethodNotAllowed},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
			if response.Code != tc.status {
				t.Fatalf("status = %d, want %d", response.Code, tc.status)
			}
			if tc.status == http.StatusOK && response.Body.String() != "ok\n" {
				t.Errorf("unexpected response %q", response.Body.String())
			}
		})
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("expected clean storage, got %v, err %v", files, err)
	}
}

func TestStartupRequiresWritableStorage(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0555); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		t.Skip("root may bypass directory permissions")
	}
	if _, err := NewHandler(dir); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected permission error, got %v", err)
	}
}

func TestConcurrentProbesPreserveOtherFiles(t *testing.T) {
	dir := t.TempDir()
	// A matching prefix alone does not establish ownership.
	other := filepath.Join(dir, "kube-verdict-existing")
	if err := os.WriteFile(other, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	handler, err := NewHandler(dir)
	if err != nil {
		t.Fatal(err)
	}

	start := make(chan struct{})
	var workers sync.WaitGroup
	for range 8 {
		workers.Go(func() {
			<-start
			for range 5 {
				for _, path := range []string{"/readyz", "/smoke"} {
					response := httptest.NewRecorder()
					handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
					if response.Code != http.StatusOK || response.Body.String() != "ok\n" {
						t.Errorf("%s: status=%d body=%q", path, response.Code, response.Body.String())
					}
				}
			}
		})
	}
	close(start)
	workers.Wait()

	if data, err := os.ReadFile(other); err != nil || string(data) != "keep" {
		t.Errorf("existing file was not preserved: data=%q err=%v", data, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Errorf("expected only the existing file, got %v, err %v", entries, err)
	}
}

func TestStorageLossAndRecovery(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "storage")
	create := func() {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	create()
	handler, err := NewHandler(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}

	check := func(path string, want int) {
		t.Helper()
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code != want {
			t.Fatalf("%s status = %d, want %d", path, response.Code, want)
		}
	}
	check("/healthz", 200)
	check("/readyz", 503)
	check("/smoke", 503)
	create()
	check("/readyz", 200)
	check("/smoke", 200)
}
