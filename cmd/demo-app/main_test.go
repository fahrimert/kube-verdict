package main

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestCheckDemo(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		pass   bool
	}{
		{"healthy", 200, "ok\n", true},
		{"storage failure", 503, "ok\n", false},
		{"unexpected body", 200, "ok\nextra", false},
		{"redirect", 302, "ok\n", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var paths []string
			err := checkDemo(testTransport(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Path)
				status, body := 200, "ok\n"
				if r.URL.Path == "/smoke" {
					status, body = tc.status, tc.body
				}
				return &http.Response{
					StatusCode: status,
					Header:     http.Header{"Location": {"/healthz"}},
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			}))
			if (err == nil) != tc.pass {
				t.Errorf("expected success=%t, got err=%v", tc.pass, err)
			}
			if strings.Join(paths, " ") != "/healthz /readyz /smoke" {
				t.Errorf("unexpected paths %v", paths)
			}
		})
	}
}
