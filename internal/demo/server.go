package demo

import (
	"fmt"
	"io"
	"log"
	"net/http"

	"github.com/fahrimert/kube-verdict/internal/load"
)

// NewHandler checks storage before the caller opens a listening socket.
func NewHandler(dir string) (http.Handler, error) {
	if err := checkWritable(dir); err != nil {
		return nil, fmt.Errorf("temporary storage check failed: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "ok\n")
	})
	mux.HandleFunc("GET /readyz", probe(dir, checkWritable))
	mux.HandleFunc("GET /smoke", probe(dir, checkRoundTrip))
	return mux, nil
}

func probe(dir string, check func(string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if err := check(dir); err != nil {
			log.Printf("%s failed: %v", r.URL.Path, err)
			http.Error(w, "storage check failed", http.StatusServiceUnavailable)
			return
		}
		load.AddServerUsage(w.Header(), r)
		io.WriteString(w, "ok\n")
	}
}
