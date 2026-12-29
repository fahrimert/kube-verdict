package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/fahrimert/kube-verdict/internal/demo"
	"github.com/fahrimert/kube-verdict/internal/load"
)

func main() {
	addr := flag.String("listen", "127.0.0.1:8080", "HTTP listen address")
	check := flag.Bool("check", false, "check the local demo on port 8080 and exit")
	measure := flag.Bool("load", false, "measure the local demo with a fixed /smoke workload and exit")
	resources := flag.Bool("resources", false, "sample server CPU and memory during the local workload")
	flag.Parse()
	if *measure || *resources {
		if flag.NFlag() != 1 || flag.NArg() != 0 {
			log.Fatal("use -load or -resources on its own")
		}
		run := load.Measure
		if *resources {
			run = load.MeasureResources
		}
		samples, err := run(context.Background(), &http.Transport{})
		if err != nil {
			log.Fatal(err)
		}
		if err := json.NewEncoder(os.Stdout).Encode(samples); err != nil {
			log.Fatal(err)
		}
		return
	}
	if *check {
		if err := checkDemo(http.DefaultTransport); err != nil {
			log.Fatal(err)
		}
		return
	}

	handler, err := demo.NewHandler("/tmp")
	if err != nil {
		log.Fatalf("Demo startup failed: %v", err)
	}

	server := &http.Server{
		Addr:              *addr,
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

// checkDemo runs inside the container without a shell or a published port.
func checkDemo(transport http.RoundTripper) error {
	client := &http.Client{
		Transport: transport,
		Timeout:   2 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	for _, path := range []string{"/healthz", "/readyz", "/smoke"} {
		resp, err := client.Get("http://127.0.0.1:8080" + path)
		if err != nil {
			return err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 4))
		resp.Body.Close()
		if err != nil {
			return err
		}
		if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
			return fmt.Errorf("%s: unexpected response (HTTP %d)", path, resp.StatusCode)
		}
		fmt.Printf("%s %d ok\n", path, resp.StatusCode)
	}
	return nil
}
