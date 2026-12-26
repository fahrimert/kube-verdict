package load

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMeasure(t *testing.T) {
	for _, tc := range []struct {
		name         string
		when, status int
		body         string
		stop         bool
	}{
		{"healthy", -1, 0, "", false},
		{"bad warmup", Warmup, 503, "ok\n", true},
		{"lost connection", Warmup + 1, 0, "", true},
		{"bad status", Warmup + 1, 503, "ok\n", false},
		{"redirect", Warmup + 2, 302, "ok\n", false},
		{"extra byte", Warmup + 3, 200, "ok\n!", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := 0
				start := time.Now()
				s, err := Measure(t.Context(), roundTrip(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.Method != "GET" || r.URL.String() != "http://127.0.0.1:8080/smoke" {
						t.Fatalf("unexpected request %v", r.URL)
					}
					status, body := 200, "ok\n"
					if calls == tc.when {
						if tc.status == 0 {
							return nil, errors.New("transport failed")
						}
						status, body = tc.status, tc.body
					}
					return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)),
						Header: http.Header{"Location": {"/unexpected"}}}, nil
				}))
				if tc.stop {
					if err == nil || calls != tc.when || Summarize(&s) != nil {
						t.Fatalf("incomplete workload accepted, calls=%d err=%v", calls, err)
					}
					return
				}
				got := Summarize(&s)
				if err != nil || calls != 310 || got == nil || got.Successful+got.Failed != 300 {
					t.Fatalf("workload: %+v, calls=%d err=%v", got, calls, err)
				}
				if tc.when > 0 && (got.Failed != 1 || got.MedianP95US != 0 || got.P95US != nil) {
					t.Fatal("invalid response improved latency")
				}
				if tc.when < 0 && (got.Failed != 0 || got.MedianP95US <= 0) {
					t.Fatal("lost successful measurements")
				}
				if time.Since(start) != 309*Interval || got.MinGapUS != Interval.Microseconds() {
					t.Fatal("unexpected probe pacing")
				}
			})
		})
	}
}

func TestCancelledLoad(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err := Measure(ctx, &http.Transport{})
	if err == nil {
		t.Fatal("cancelled load accepted")
	}
}

func TestLoadTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		s, err := Measure(t.Context(), roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			if calls > Warmup {
				return nil, context.DeadlineExceeded
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok\n"))}, nil
		}))
		if !errors.Is(err, context.DeadlineExceeded) || calls != Warmup+1 || Summarize(&s) != nil {
			t.Fatalf("timeout did not stop the measurement: calls=%d err=%v", calls, err)
		}
	})
}

func TestSlowResponses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var last time.Time
		calls := 0
		s, err := Measure(t.Context(), roundTrip(func(r *http.Request) (*http.Response, error) {
			if !last.IsZero() && time.Since(last) < Interval {
				t.Fatal("burst after a slow response")
			}
			last = time.Now()
			calls++
			if calls%2 == 0 {
				select {
				case <-time.After(250 * time.Millisecond):
				case <-r.Context().Done():
					return nil, r.Context().Err()
				}
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("ok\n"))}, nil
		}))
		if !errors.Is(err, context.DeadlineExceeded) || calls >= Warmup+Rounds*Requests || Summarize(&s) != nil {
			t.Fatalf("workload deadline not enforced: calls=%d err=%v", calls, err)
		}
	})
}

func TestRoundP95(t *testing.T) {
	s := Samples{Warmed: Warmup, MinGapUS: Interval.Microseconds()}
	for _, scale := range []int64{2, 3, 1} {
		var times []int64
		for i := int64(100); i > 0; i-- {
			times = append(times, scale*i)
		}
		s.RoundsUS = append(s.RoundsUS, times)
	}
	got := Summarize(&s)
	if got == nil || !slices.Equal(got.P95US, []int64{190, 285, 95}) || got.MedianP95US != 190 || s.RoundsUS[0][0] != 200 {
		t.Fatalf("wrong p95s: %+v", got)
	}
	for _, bad := range []int64{-2, 0, 2000001} {
		s.RoundsUS[0][0] = bad
		if Summarize(&s) != nil {
			t.Fatal("invalid duration accepted")
		}
	}
}
