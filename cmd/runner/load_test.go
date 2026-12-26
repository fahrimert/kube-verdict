package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/fahrimert/kube-verdict/internal/evidence"
	"github.com/fahrimert/kube-verdict/internal/load"
	"github.com/fahrimert/kube-verdict/internal/validation"
)

func fixedLoad(us int64) *load.Samples {
	s := &load.Samples{Warmed: load.Warmup, MinGapUS: load.Interval.Microseconds()}
	for range load.Rounds {
		times := make([]int64, load.Requests)
		for i := range times {
			times[i] = us
		}
		s.RoundsUS = append(s.RoundsUS, times)
	}
	return s
}

func TestLoadEvidence(t *testing.T) {
	for _, tc := range []struct {
		name    string
		base, b int64
		change  func([]record)
		want    validation.Verdict
	}{
		{"absolute limit", 1000, 3000, nil, validation.Pass},
		{"absolute regression", 1000, 3001, nil, validation.Fail},
		{"relative limit", 20000, 25000, nil, validation.Pass},
		{"relative regression", 20000, 25001, nil, validation.Fail},
		{"HTTP failure", 500, 500, func(r []record) { r[2].Load.RoundsUS[0][5] = load.InvalidResponse }, validation.Fail},
		{"unhealthy baseline", 500, 500, func(r []record) { r[0].Load.RoundsUS[2][99] = load.InvalidResponse }, validation.Inconclusive},
		{"warmup missing", 500, 500, func(r []record) { r[2].Load.Warmed-- }, validation.Inconclusive},
		{"too fast", 500, 500, func(r []record) { r[0].Load.MinGapUS-- }, validation.Inconclusive},
		{"missing B", 500, 500, func(r []record) { r[2].Load = nil }, validation.Inconclusive},
		{"incomplete sample", 500, 500, func(r []record) { r[0].Load.RoundsUS[0] = r[0].Load.RoundsUS[0][:99] }, validation.Inconclusive},
		{"extra round", 500, 500, func(r []record) { r[2].Load.RoundsUS = append(r[2].Load.RoundsUS, r[2].Load.RoundsUS[0]) }, validation.Inconclusive},
		{"load on A", 500, 500, func(r []record) { r[1].Load = r[0].Load }, validation.Inconclusive},
		{"other image", 500, 500, func(r []record) { r[2].Image = "sha256:" + strings.Repeat("e", 64) }, validation.Inconclusive},
		{"missing policy", 500, 500, func(r []record) { r[2].ReadOnly = nil }, validation.Inconclusive},
		{"cleanup missing", 500, 500, nil, validation.Inconclusive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := observations()
			r[0].Load, r[2].Load = fixedLoad(tc.base), fixedLoad(tc.b)
			if tc.change != nil {
				tc.change(r)
			}
			report := evidence.New("kv-abcdef012345", time.Now())
			report.Load = &evidence.LoadComparison{}
			data := encode(t, r)
			if tc.name != "cleanup missing" {
				data = append(data, cleaned...)
			}
			evaluateRun(&report, data, nil)
			if report.Load.Verdict != tc.want || report.Load.Reason == "" || report.Cost != validation.NotRun || report.Resilience != validation.NotRun {
				t.Fatalf("load verdict: %+v", report.Load)
			}
		})
	}
}

func TestLoadCommand(t *testing.T) {
	for _, us := range []int64{200, 3000} {
		t.Chdir(t.TempDir())
		if err := os.MkdirAll("test/sandbox", 0700); err != nil {
			t.Fatal(err)
		}
		const fake = `[[ $3 == load ]] || exit 1
cat records
printf '{"cleaned":"%s"}\n' "$2"
`
		r := observations()
		r[0].Load, r[2].Load = fixedLoad(300), fixedLoad(us)
		if err := os.WriteFile("test/sandbox/run.sh", []byte(fake), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("records", encode(t, r), 0600); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		report, err := experiment(t.Context(), "kv-abcdef012345", time.Minute, options{load: true}, &out)
		if (err != nil) != (us > 2300) || report.Load == nil || report.Load.LimitUS != 2300 || report.Scenarios[2].Verdict != validation.Pass {
			t.Fatalf("unexpected command result: %s %v", out.String(), err)
		}
		dir := "reports/" + report.RunID
		data, err := os.ReadFile(dir + "/evidence.json")
		var saved evidence.Report
		if err != nil || json.Unmarshal(data, &saved) != nil || saved.Load == nil || saved.Load.Verdict != report.Load.Verdict || strings.Contains(string(data), "rounds_us") {
			t.Fatal("load summary missing or raw samples leaked")
		}
		md, err := os.ReadFile(dir + "/report.md")
		if err != nil || !strings.Contains(string(md), "Local HTTP load · "+string(report.Load.Verdict)) || !strings.Contains(string(md), "2300 µs") {
			t.Fatal("Markdown load summary missing")
		}
	}
}

func TestLoadIsolation(t *testing.T) {
	r := observations()
	r[0].Load, r[2].Load = fixedLoad(100), fixedLoad(100)
	report := evidence.New("kv-abcdef012345", time.Now())
	evaluateRun(&report, append(encode(t, r), cleaned...), nil)
	if report.Failure == "" || report.Load != nil || report.Scenarios[2].Verdict != validation.Inconclusive {
		t.Fatal("ordinary run accepted load records")
	}
}
