// Package load defines the fixed, single-client /smoke experiment.
package load

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"
)

const (
	Warmup                = 10
	Rounds                = 3
	Requests              = 100
	Interval              = 20 * time.Millisecond
	InvalidResponse int64 = -1
	RequestTimeout        = 2 * time.Second
	Timeout               = 30 * time.Second
)

// Only InvalidResponse denotes an observed bad HTTP response. Zero is
// reserved for missing measurements, including JSON null.
type Samples struct {
	Resources []Usage   `json:"resources,omitempty"`
	Warmed    int       `json:"warmed"`
	MinGapUS  int64     `json:"min_gap_us"`
	RoundsUS  [][]int64 `json:"rounds_us"`
}

func Measure(ctx context.Context, transport http.RoundTripper) (Samples, error) {
	return measure(ctx, transport, false)
}

func MeasureResources(ctx context.Context, transport http.RoundTripper) (Samples, error) {
	return measure(ctx, transport, true)
}

func measure(ctx context.Context, transport http.RoundTripper, resources bool) (Samples, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	client := &http.Client{
		Transport: transport, Timeout: RequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	defer client.CloseIdleConnections()
	s := Samples{MinGapUS: Timeout.Microseconds(), RoundsUS: make([][]int64, Rounds)}
	var last time.Time
	for i := range Warmup + Rounds*Requests {
		// Space starts relative to the last actual start. Never catch up
		// with a burst when the server or scheduler falls behind.
		if !last.IsZero() {
			if wait := Interval - time.Since(last); wait > 0 {
				select {
				case <-ctx.Done():
					return Samples{}, ctx.Err()
				case <-time.After(wait):
				}
			}
			now := time.Now()
			s.MinGapUS = min(s.MinGapUS, now.Sub(last).Microseconds())
			last = now
		} else {
			last = time.Now()
		}
		var sample *Usage
		if n := i + 1 - Warmup; resources && n >= 0 && n%Requests == 0 {
			s.Resources = append(s.Resources, Usage{})
			sample = &s.Resources[len(s.Resources)-1]
		}
		us, err := request(ctx, client, sample)
		if err != nil {
			return Samples{}, err
		}
		if i < Warmup {
			if us == InvalidResponse {
				return Samples{}, errors.New("load warmup did not complete successfully")
			}
			s.Warmed++
			continue
		}
		round := (i - Warmup) / Requests
		s.RoundsUS[round] = append(s.RoundsUS[round], us)
	}
	return s, ctx.Err()
}

func request(ctx context.Context, client *http.Client, sample *Usage) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:8080/smoke", nil)
	if err != nil {
		return 0, err
	}
	if sample != nil {
		req.Header.Set(sampleHeader, "1")
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4))
	elapsed := time.Since(start)
	if err != nil {
		return 0, err
	}
	if elapsed > RequestTimeout {
		return 0, context.DeadlineExceeded
	}
	if resp.StatusCode != http.StatusOK || string(body) != "ok\n" {
		return InvalidResponse, nil
	}
	if sample != nil {
		sample.CPUUS = readCounter(resp.Header, cpuHeader)
		sample.RSSKiB = readCounter(resp.Header, rssHeader)
	}
	return max(1, elapsed.Microseconds()), nil
}

type Summary struct {
	MinGapUS    int64   `json:"min_gap_us"`
	Successful  int     `json:"successful"`
	Failed      int     `json:"failed"`
	P95US       []int64 `json:"round_p95_us,omitempty"`
	MedianP95US int64   `json:"median_p95_us,omitempty"`
}

// Summarize requires complete rounds. Only report latency when all
// requests succeeded, so fast errors can never improve the comparison.
func Summarize(s *Samples) *Summary {
	if s == nil || s.Warmed != Warmup || len(s.RoundsUS) != Rounds ||
		s.MinGapUS < Interval.Microseconds() || s.MinGapUS > Timeout.Microseconds()/(Warmup+Rounds*Requests-1) {
		return nil
	}
	out := &Summary{MinGapUS: s.MinGapUS}
	for _, times := range s.RoundsUS {
		if len(times) != Requests {
			return nil
		}
		for _, us := range times {
			switch {
			case us == InvalidResponse:
				out.Failed++
			case us <= 0 || us > RequestTimeout.Microseconds():
				return nil
			default:
				out.Successful++
			}
		}
	}
	if out.Failed != 0 {
		return out
	}
	for _, times := range s.RoundsUS {
		sorted := slices.Clone(times)
		slices.Sort(sorted)
		out.P95US = append(out.P95US, sorted[(95*Requests+99)/100-1])
	}
	p95 := slices.Clone(out.P95US)
	slices.Sort(p95)
	out.MedianP95US = p95[Rounds/2]
	return out
}
