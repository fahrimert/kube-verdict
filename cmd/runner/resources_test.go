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

func usageLoad(perRequest, rss int64) *load.Samples {
	s := fixedLoad(1000)
	for i := range load.Rounds + 1 {
		s.Resources = append(s.Resources, load.Usage{CPUUS: 200000 + int64(i)*perRequest*load.Requests, RSSKiB: rss})
	}
	// Warmup must not affect the comparison.
	s.Resources[0].RSSKiB = 45000
	return s
}

func TestResourceEvidence(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func([]record)
		want validation.Verdict
	}{
		{"at both floors", nil, validation.Pass},
		{"one microsecond over", func(r []record) { r[2].Load.Resources[3].CPUUS++ }, validation.Fail},
		{"middle RSS spike", func(r []record) { r[2].Load.Resources[2].RSSKiB++ }, validation.Fail},
		{"relative limits", func(r []record) { r[0].Load = usageLoad(1000, 15000); r[2].Load = usageLoad(1250, 18000) }, validation.Pass},
		{"relative regressions", func(r []record) { r[0].Load = usageLoad(1000, 15000); r[2].Load = usageLoad(1251, 18001) }, validation.Fail},
		{"missing warmup", func(r []record) { r[2].Load.Resources = r[2].Load.Resources[1:] }, validation.Inconclusive},
		{"extra counter", func(r []record) { r[0].Load.Resources = append(r[0].Load.Resources, load.Usage{}) }, validation.Inconclusive},
		{"zero RSS", func(r []record) { r[2].Load.Resources[1].RSSKiB = 0 }, validation.Inconclusive},
		{"invalid CPU", func(r []record) { r[2].Load.Resources[1].CPUUS = 10 }, validation.Inconclusive},
		{"overflow", func(r []record) { r[2].Load.Resources[3].CPUUS = 1<<63 - 1 }, validation.Inconclusive},
		{"bad reference", func(r []record) { r[0].Load.RoundsUS[1][0] = load.InvalidResponse }, validation.Inconclusive},
		{"invalid B response", func(r []record) { r[2].Load.RoundsUS[1][0] = load.InvalidResponse }, validation.Inconclusive},
		{"different image", func(r []record) { r[2].Image = "sha256:" + strings.Repeat("f", 64) }, validation.Inconclusive},
		{"missing policy", func(r []record) { r[2].ReadOnly = nil }, validation.Inconclusive},
		{"missing load", func(r []record) { r[2].Load = nil }, validation.Inconclusive},
		{"cleanup missing", nil, validation.Inconclusive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := observations()
			r[0].Load, r[2].Load = usageLoad(200, 7000), usageLoad(300, 9048)
			if tc.edit != nil {
				tc.edit(r)
			}
			report := evidence.New("kv-abcdef012345", time.Now())
			report.Load = &evidence.LoadComparison{}
			report.Resources = &evidence.ResourceComparison{}
			data := encode(t, r)
			if tc.name != "cleanup missing" {
				data = append(data, cleaned...)
			}
			evaluateRun(&report, data, nil)
			if report.Resources.Verdict != tc.want || report.Resources.Reason == "" || report.Cost != validation.NotRun || report.Resilience != validation.NotRun {
				t.Fatalf("unexpected resources %+v", report.Resources)
			}
		})
	}
}

func TestResourceCommand(t *testing.T) {
	for _, cpu := range []int64{200, 301, 0} {
		t.Chdir(t.TempDir())
		if err := os.MkdirAll("test/sandbox", 0700); err != nil {
			t.Fatal(err)
		}
		const script = `[[ $3 == resources ]] || exit 1
cat records
printf '{"cleaned":"%s"}\n' "$2"
`
		r := observations()
		r[0].Load, r[2].Load = usageLoad(200, 7000), usageLoad(cpu, 8000)
		if err := os.WriteFile("test/sandbox/run.sh", []byte(script), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile("records", encode(t, r), 0600); err != nil {
			t.Fatal(err)
		}
		var out strings.Builder
		report, err := experiment(t.Context(), "kv-abcdef012345", time.Minute, options{resources: true}, &out)
		if (err != nil) != (cpu != 200) || report.Load.Verdict != validation.Pass || report.Resources == nil {
			t.Fatalf("unexpected command result: %s %v", out.String(), err)
		}
		dir := "reports/" + report.RunID
		data, err := os.ReadFile(dir + "/evidence.json")
		var saved evidence.Report
		if err != nil || json.Unmarshal(data, &saved) != nil || saved.Resources == nil || saved.Resources.Verdict != report.Resources.Verdict || saved.Resources.Baseline.CPUUS != 60000 || saved.Resources.Baseline.MaxRSSKiB != 7000 {
			t.Fatal("unexpected JSON summary")
		}
		md, err := os.ReadFile(dir + "/report.md")
		if err != nil || !strings.Contains(string(md), "Server resources · "+string(report.Resources.Verdict)) || !strings.Contains(string(md), "200.00") {
			t.Fatal("Markdown resource summary missing")
		}
	}
}

func TestResourceIsolation(t *testing.T) {
	r := observations()
	r[0].Load, r[2].Load = usageLoad(200, 7000), usageLoad(300, 9048)
	report := evidence.New("kv-abcdef012345", time.Now())
	report.Load = &evidence.LoadComparison{}
	evaluateRun(&report, append(encode(t, r), cleaned...), nil)
	if report.Failure == "" || report.Resources != nil || report.Load.Verdict != validation.Inconclusive {
		t.Fatal("plain load accepted resource data")
	}
}
