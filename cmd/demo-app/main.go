package main

import (
	"log"
	"net/http"
	"time"

	"github.com/fahrimert/kube-verdict/internal/demo"
)

func main() {
	handler, err := demo.NewHandler("/tmp")
	if err != nil {
		log.Fatalf("Demo startup failed: %v", err)
	}

	server := &http.Server{
		Addr:              "127.0.0.1:8080",
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	log.Printf("Starting demo at http://%s/healthz", server.Addr)
	if err := server.ListenAndServe(); err != nil {
		log.Fatalf("Demo server failed: %v", err)
	}
}
