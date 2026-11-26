package load

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Metrics is one reading of the server's metrics endpoint: every sample by
// its full name with labels, such as launchway_runs_started_total or
// launchway_db_query_duration_seconds_count{family="insert"}.
type Metrics map[string]float64

// ParseMetrics reads the text exposition format. Comment lines and lines it
// cannot read are skipped.
func ParseMetrics(r io.Reader) Metrics {
	m := Metrics{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.LastIndexByte(line, ' ')
		if i < 0 {
			continue
		}
		v, err := strconv.ParseFloat(line[i+1:], 64)
		if err != nil {
			continue
		}
		m[strings.TrimSpace(line[:i])] = v
	}
	return m
}

// Sum adds the samples of a metric of this name, whatever their labels.
func (m Metrics) Sum(name string) float64 {
	var s float64
	for k, v := range m {
		if k == name || strings.HasPrefix(k, name+"{") {
			s += v
		}
	}
	return s
}

// Get returns one sample by its exact name with labels.
func (m Metrics) Get(key string) float64 { return m[key] }

// Scraper reads a metrics endpoint.
type Scraper struct {
	URL   string // such as http://127.0.0.1:9102/metrics
	Token string
	HTTP  *http.Client
}

// Scrape reads the endpoint once.
func (s *Scraper) Scrape(ctx context.Context) (Metrics, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL, nil)
	if err != nil {
		return nil, err
	}
	if s.Token != "" {
		req.Header.Set("Authorization", "Bearer "+s.Token)
	}
	hc := s.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("metrics: HTTP %d", resp.StatusCode)
	}
	return ParseMetrics(resp.Body), nil
}

// ProcSample is the CPU time and resident memory of a process.
type ProcSample struct {
	CPU time.Duration // user plus system time so far
	RSS uint64        // resident bytes
}

// ReadProc reads /proc for a process. It returns false where /proc has no
// such files (not Linux) or the process is gone.
func ReadProc(pid int) (ProcSample, bool) {
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return ProcSample{}, false
	}
	// The command name may hold spaces; the fields that matter follow its closing parenthesis.
	s := string(stat)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:])
	if len(f) < 13 {
		return ProcSample{}, false
	}
	ut, _ := strconv.ParseUint(f[11], 10, 64)
	st, _ := strconv.ParseUint(f[12], 10, 64)
	const ticksPerSecond = 100 // USER_HZ, 100 on every Linux platform Go supports
	out := ProcSample{CPU: time.Duration(ut+st) * time.Second / ticksPerSecond}
	if mem, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid)); err == nil {
		if g := strings.Fields(string(mem)); len(g) >= 2 {
			pages, _ := strconv.ParseUint(g[1], 10, 64)
			out.RSS = pages * uint64(os.Getpagesize())
		}
	}
	return out, true
}
