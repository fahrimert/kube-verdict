package load

import (
	"bytes"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"syscall"
)

const (
	sampleHeader = "X-KubeVerdict-Sample"
	cpuHeader    = "X-KubeVerdict-CPU-Us"
	rssHeader    = "X-KubeVerdict-RSS-KiB"
)

// Usage is a server process snapshot. Zero means unavailable for either field.
type Usage struct {
	CPUUS  int64 `json:"cpu_us"`
	RSSKiB int64 `json:"rss_kib"`
}

// AddServerUsage runs in the server, never in the separate load generator.
// Only local /smoke requests can ask for the two counters.
func AddServerUsage(h http.Header, r *http.Request) {
	if r.URL.Path != "/smoke" || r.Header.Get(sampleHeader) != "1" {
		return
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || !peer.Addr().IsLoopback() {
		return
	}
	data, err := os.ReadFile("/proc/self/smaps_rollup")
	if err != nil {
		return
	}
	rss := residentKiB(data)
	var u syscall.Rusage
	if rss == 0 || syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return
	}
	cpu := (u.Utime.Nano() + u.Stime.Nano()) / 1000
	h.Set(cpuHeader, strconv.FormatInt(cpu, 10))
	h.Set(rssHeader, strconv.FormatInt(rss, 10))
}

func residentKiB(data []byte) int64 {
	for line := range bytes.Lines(data) {
		if bytes.HasPrefix(line, []byte("Rss:")) {
			fields := bytes.Fields(line)
			if len(fields) == 3 && string(fields[2]) == "kB" {
				n, err := strconv.ParseInt(string(fields[1]), 10, 64)
				if err == nil && n > 0 {
					return n
				}
			}
			return 0
		}
	}
	return 0
}

func readCounter(h http.Header, name string) int64 {
	values := h.Values(name)
	if len(values) != 1 {
		return 0
	}
	n, err := strconv.ParseInt(values[0], 10, 64)
	if err != nil || n <= 0 {
		return 0
	}
	return n
}
