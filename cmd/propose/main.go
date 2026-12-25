// Command propose renders a single local suggestion without deploying it.
package main

import (
	"fmt"
	"os"

	"github.com/fahrimert/kube-verdict/internal/proposal"
)

func main() {
	if len(os.Args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: propose < suggestion.json")
		os.Exit(2)
	}
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	baseline, err := os.Open("deploy/demo/baseline.yaml")
	if err != nil {
		return err
	}
	defer baseline.Close()
	candidate, err := proposal.Generate(baseline, os.Stdin)
	if err != nil {
		return err
	}
	_, err = os.Stdout.Write(append(candidate, '\n'))
	return err
}
