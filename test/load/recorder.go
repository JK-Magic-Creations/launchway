package load

import (
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

// routeHeader names, on a request the harness makes itself, the route to
// record it under. The transport removes it before the request is sent.
const routeHeader = "X-Load-Route"

// Recorder is an http.RoundTripper that counts and times every request, by
// route. Requests of the Station protocol are recorded under their path
// after /api/runner/; the harness names its own.
type Recorder struct {
	Next http.RoundTripper

	mu     sync.Mutex
	routes map[string]*routeStat
	frozen bool
}

type routeStat struct {
	status  map[int]int // 0 is a transport error
	samples []time.Duration
}

// NewRecorder wraps a transport.
func NewRecorder(next http.RoundTripper) *Recorder {
	return &Recorder{Next: next, routes: map[string]*routeStat{}}
}

// Freeze stops recording. The harness freezes the recorder before it stops the Stations, so that the
// requests that stopping cancels are not counted as errors.
func (r *Recorder) Freeze() {
	r.mu.Lock()
	r.frozen = true
	r.mu.Unlock()
}

// RoundTrip sends the request and records how it went.
func (r *Recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	route := req.Header.Get(routeHeader)
	if route != "" {
		req = req.Clone(req.Context())
		req.Header.Del(routeHeader)
	} else {
		route = routeOf(req.URL.Path)
	}
	start := time.Now()
	resp, err := r.Next.RoundTrip(req)
	took := time.Since(start)
	code := 0
	if err == nil {
		code = resp.StatusCode
	}
	r.mu.Lock()
	if r.frozen {
		r.mu.Unlock()
		return resp, err
	}
	st := r.routes[route]
	if st == nil {
		st = &routeStat{status: map[int]int{}}
		r.routes[route] = st
	}
	st.status[code]++
	st.samples = append(st.samples, took)
	r.mu.Unlock()
	return resp, err
}

// routeOf names a request by its path: the part after /api/runner/ for the
// Station protocol, the whole path otherwise.
func routeOf(path string) string {
	if i := strings.Index(path, "/api/runner/"); i >= 0 {
		return strings.TrimPrefix(path[i:], "/api/runner/")
	}
	return path
}

// RouteReport is what was seen of one route.
type RouteReport struct {
	Count   int         `json:"count"`
	Errors  int         `json:"errors"` // transport errors and statuses from 400, except 410 and 409, which are answers the protocol expects
	Status  map[int]int `json:"status"`
	Latency Dist        `json:"latency"`
}

// longPolls are the routes that wait for work on purpose: their latency is
// the wait, not the server's speed, so it is not reported as latency.
var longPolls = map[string]bool{"v1/lease": true, "v1/deploy/lease": true, "v1/deploy/watch": true, "v1/deploy/commands": true, "v1/deploy/inspect": true}

// Routes returns the report of every route, and the totals.
func (r *Recorder) Routes() (routes map[string]RouteReport, total, errs int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	routes = map[string]RouteReport{}
	for name, st := range r.routes {
		rr := RouteReport{Status: map[int]int{}}
		for code, n := range st.status {
			rr.Status[code] += n
			rr.Count += n
			if code == 0 || (code >= 400 && code != http.StatusGone && code != http.StatusConflict) {
				rr.Errors += n
			}
		}
		if !longPolls[name] {
			rr.Latency = Summarize(st.samples)
		}
		routes[name] = rr
		total += rr.Count
		errs += rr.Errors
	}
	return routes, total, errs
}

// RouteNames lists the routes of a report, busiest first.
func RouteNames(routes map[string]RouteReport) []string {
	names := make([]string, 0, len(routes))
	for n := range routes {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		if routes[names[i]].Count != routes[names[j]].Count {
			return routes[names[i]].Count > routes[names[j]].Count
		}
		return names[i] < names[j]
	})
	return names
}
