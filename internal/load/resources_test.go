package load

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
)

func TestResourceSampleSchedule(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		var boundaries []int
		transport := roundTrip(func(r *http.Request) (*http.Response, error) {
			calls++
			h := http.Header{}
			if r.Header.Get(sampleHeader) == "1" {
				boundaries = append(boundaries, calls)
				h.Set(cpuHeader, strconv.Itoa(calls*200))
				h.Set(rssHeader, "7300")
			}
			return &http.Response{StatusCode: 200, Header: h, Body: io.NopCloser(strings.NewReader("ok\n"))}, nil
		})
		s, err := MeasureResources(t.Context(), transport)
		if err != nil || calls != 310 || !slices.Equal(boundaries, []int{10, 110, 210, 310}) || len(s.Resources) != 4 {
			t.Fatalf("unexpected sample times %v, calls=%d err=%v", boundaries, calls, err)
		}
		for i, u := range s.Resources {
			if u.CPUUS != int64(boundaries[i]*200) || u.RSSKiB != 7300 {
				t.Fatalf("unexpected counters %+v", u)
			}
		}
		calls, boundaries = 0, nil
		plain, err := Measure(t.Context(), transport)
		if err != nil || calls != 310 || len(boundaries) != 0 || plain.Resources != nil {
			t.Fatal("ordinary load requested counters")
		}
	})
}

func TestServerCounterScope(t *testing.T) {
	for _, tc := range []struct {
		peer, path, request string
		allowed             bool
	}{
		{"127.0.0.1:4050", "/smoke", "1", true},
		{"127.0.0.1:4050", "/smoke", "", false},
		{"127.0.0.1:4050", "/readyz", "1", false},
		{"192.0.2.1:4040", "/smoke", "1", false},
		{"bad address", "/smoke", "1", false},
	} {
		r := httptest.NewRequest(http.MethodGet, tc.path, nil)
		r.RemoteAddr = tc.peer
		r.Header.Set(sampleHeader, tc.request)
		r.Header.Set("X-Forwarded-For", "127.0.0.1")
		h := http.Header{}
		AddServerUsage(h, r)
		if tc.allowed {
			if readCounter(h, cpuHeader) <= 0 || readCounter(h, rssHeader) <= 0 {
				t.Fatalf("expected Linux process counters: %v", h)
			}
		} else if len(h) != 0 {
			t.Fatalf("unexpected counters for %+v", tc)
		}
	}
}

func TestResourceParsing(t *testing.T) {
	if residentKiB([]byte("header\nRss: 456 kB\nPss: 300 kB\n")) != 456 {
		t.Fatal("lost RSS")
	}
	for _, data := range []string{"", "Pss: 100 kB", "Rss: -1 kB", "Rss: 10 bytes", "Rss: bogus kB", "Rss: 99999999999999999999999 kB"} {
		if residentKiB([]byte(data)) != 0 {
			t.Fatalf("accepted %q", data)
		}
	}
	for _, values := range [][]string{nil, {"0"}, {"-3"}, {"100", "200"}, {"500.5"}, {"99999999999999999999999999"}} {
		h := http.Header{}
		for _, v := range values {
			h.Add(cpuHeader, v)
		}
		if readCounter(h, cpuHeader) != 0 {
			t.Fatalf("accepted counters %q", values)
		}
	}
}
