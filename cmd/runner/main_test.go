package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestRunnerExit(t *testing.T) {
	// Simulate a sandbox returning valid measurements before its cleanup trap.
	// No cluster or Docker daemon is used in this test.
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("test/sandbox", 0700); err != nil {
		t.Fatal(err)
	}
	script := []byte("cat observations.jsonl\nexit \"$CLEANUP_EXIT\"\n")
	if err := os.WriteFile("test/sandbox/run.sh", script, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                            string
		cleanup                         string
		bothPass, expectDemo, wantError bool
	}{
		{"failed cleanup suppresses decisions", "1", false, false, true},
		{"normal comparison", "0", false, false, false},
		{"both passed", "0", true, false, false},
		{"demo regression", "0", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CLEANUP_EXIT", tc.cleanup)
			r := observations()
			if tc.bothPass {
				r[1] = r[2]
				r[1].UID, r[1].Scenario = "a", "candidate-a"
			}
			if err := os.WriteFile("observations.jsonl", encode(t, r), 0600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			err := run(tc.expectDemo, &out)
			if (err != nil) != tc.wantError {
				t.Fatalf("unexpected result: %v, %q", err, out.String())
			}
			if tc.cleanup != "0" {
				if out.Len() != 0 || !strings.Contains(err.Error(), "INCONCLUSIVE") {
					t.Fatalf("published results despite cleanup failure: %v %q", err, out.String())
				}
			} else if !strings.Contains(out.String(), "candidate-b: PASS") {
				t.Fatalf("missing decision: %q", out.String())
			}
		})
	}
}
