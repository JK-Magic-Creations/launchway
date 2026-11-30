// Package profiling serves Go profiles of a running process: CPU, heap, allocations, goroutines, lock
// contention and a short execution trace. It is the only package that does, and it never uses net/http/pprof:
// that package registers its routes on the process-wide default mux as a side effect of being imported, which
// is one stray http.ListenAndServe(addr, nil) away from the public port. Here the routes live on a handler
// that the caller mounts on the metrics listener and nowhere else (internal/archtest holds this).
//
// What is served is a safe set. A heap profile shows where memory was allocated, never what it holds; a heap
// dump is not offered. The command line (which can hold secrets) and the environment are not served. Text
// forms of the goroutine profile, which print stack arguments, are not served either: only the binary format
// that `go tool pprof` reads.
//
// Access: a profile is refused unless a token is configured and sent as "Authorization: Bearer <token>"; the
// comparison takes the same time whatever the guess. CPU profiles and traces have a hard upper bound on their
// duration, and only one of the two runs at a time, so the endpoint cannot be used to load the process.
package profiling

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"runtime"
	"runtime/pprof"
	"runtime/trace"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Prefix is where the routes live on the listener.
const Prefix = "/debug/pprof/"

// MaxSecondsLimit is the highest value MaxSeconds may be set to.
const MaxSecondsLimit = 300

// traceMaxSeconds bounds an execution trace more tightly than a CPU profile: a trace of a busy process grows by
// megabytes a second.
const traceMaxSeconds = 30

// Settings are the operator's choices.
type Settings struct {
	// Enabled serves the routes at all. Off: every route answers 404.
	Enabled bool
	// MaxSeconds is the longest a CPU profile may run (an execution trace is held to 30 as well). A longer request is refused.
	MaxSeconds int
	// MutexFraction samples on average 1 in this many contended mutex events; 0 is off.
	MutexFraction int
	// BlockRate samples one blocking event per this many nanoseconds spent blocked; 0 is off.
	BlockRate int
}

// Defaults are on, 60 seconds at most, and no mutex or block sampling: both cost run time while they sample.
func Defaults() Settings { return Settings{Enabled: true, MaxSeconds: 60} }

// Check validates the settings.
func (s Settings) Check() error {
	if s.MaxSeconds < 1 || s.MaxSeconds > MaxSecondsLimit {
		return fmt.Errorf("the longest profile must be from 1 to %d seconds", MaxSecondsLimit)
	}
	if s.MutexFraction < 0 {
		return fmt.Errorf("the mutex sampling fraction must be 0 (off) or more")
	}
	if s.BlockRate < 0 {
		return fmt.Errorf("the block sampling rate must be 0 (off) or more")
	}
	return nil
}

// Apply sets the process-wide sampling rates. Call it once at start.
func (s Settings) Apply() {
	if !s.Enabled {
		return
	}
	runtime.SetMutexProfileFraction(s.MutexFraction)
	runtime.SetBlockProfileRate(s.BlockRate)
}

// Event is one profile that was taken, for the audit log or the process log.
type Event struct {
	Profile string // heap, profile (CPU), trace and so on
	Seconds int    // 0 for a snapshot
	Who     string // the identity of the token when known, else a fixed label
	Remote  string // the client's address
}

// Options are what Handler needs.
type Options struct {
	// Token is the bearer token. Empty: every request is refused.
	Token    string
	Settings Settings
	// Record is called when a profile starts, after the token check. Nil: nothing is recorded.
	Record func(Event)
	// Refused is called with the client's address for a request the token check turned away. Nil: nothing.
	Refused func(remote, profile string)
}

// snapshots are the profiles taken at once, by their runtime/pprof names.
var snapshots = []string{"heap", "allocs", "goroutine", "mutex", "block"}

type handler struct {
	o    Options
	busy sync.Mutex // held for the length of a CPU profile or trace
}

// Handler serves the profile routes under Prefix.
func Handler(o Options) http.Handler {
	h := &handler{o: o}
	mux := http.NewServeMux()
	mux.HandleFunc(Prefix, h.guard(h.index))
	for _, n := range snapshots {
		mux.HandleFunc("/debug/pprof/"+n, h.guard(h.snapshot(n)))
	}
	mux.HandleFunc("/debug/pprof/profile", h.guard(h.cpu))
	mux.HandleFunc("/debug/pprof/trace", h.guard(h.trace))
	return mux
}

// guard applies, in order: the off switch (404), the method, the token rule.
func (h *handler) guard(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.o.Settings.Enabled {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if h.o.Token == "" {
			http.Error(w, "profiles are refused because no metrics token is configured; set one to use them", http.StatusForbidden)
			return
		}
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(h.o.Token)) != 1 {
			if h.o.Refused != nil {
				h.o.Refused(r.RemoteAddr, strings.TrimPrefix(r.URL.Path, Prefix))
			}
			w.Header().Set("WWW-Authenticate", `Bearer realm="profiles"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "profiles are read with GET", http.StatusMethodNotAllowed)
			return
		}
		next(w, r)
	}
}

func (h *handler) record(r *http.Request, profile string, seconds int) {
	if h.o.Record != nil {
		h.o.Record(Event{Profile: profile, Seconds: seconds, Who: "metrics token", Remote: r.RemoteAddr})
	}
}

func (h *handler) index(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != Prefix {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "Profiles, read with go tool pprof (see the profiling guide):\n\n")
	for _, n := range snapshots {
		fmt.Fprintf(w, "  %s%s\n", Prefix, n)
	}
	fmt.Fprintf(w, "  %sprofile?seconds=N   CPU, N from 1 to %d\n", Prefix, h.o.Settings.MaxSeconds)
	fmt.Fprintf(w, "  %strace?seconds=N     execution trace, N from 1 to %d\n", Prefix, min(h.o.Settings.MaxSeconds, traceMaxSeconds))
}

func (h *handler) snapshot(name string) func(http.ResponseWriter, *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		p := pprof.Lookup(name)
		if p == nil {
			http.NotFound(w, r)
			return
		}
		h.record(r, name, 0)
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.pb.gz"`)
		_ = p.WriteTo(w, 0) // debug 0: the binary format, no text with stack arguments
	}
}

// seconds reads and checks ?seconds=. A missing value is 30 or the limit if lower.
func (h *handler) seconds(w http.ResponseWriter, r *http.Request, limit int) (int, bool) {
	v := r.URL.Query().Get("seconds")
	if v == "" {
		return min(30, limit), true
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		http.Error(w, "seconds must be a whole number of 1 or more", http.StatusBadRequest)
		return 0, false
	}
	if n > limit {
		http.Error(w, fmt.Sprintf("seconds is at most %d on this installation (observability.profiling.max_seconds); a longer profile is refused, not shortened", limit), http.StatusBadRequest)
		return 0, false
	}
	return n, true
}

// run takes the one slot, holds the response open for the duration and ends early if the client leaves.
func (h *handler) run(w http.ResponseWriter, r *http.Request, name string, limit int, start func(http.ResponseWriter) error, stop func()) {
	secs, ok := h.seconds(w, r, limit)
	if !ok {
		return
	}
	if !h.busy.TryLock() {
		http.Error(w, "a CPU profile or trace is already running; only one runs at a time, try again when it ends", http.StatusConflict)
		return
	}
	defer h.busy.Unlock()
	// The listener's write timeout is shorter than a profile.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Duration(secs)*time.Second + 30*time.Second))
	h.record(r, name, secs)
	w.Header().Set("Content-Type", "application/octet-stream")
	ext := ".pb.gz"
	if name == "trace" {
		ext = ".out"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+ext+`"`)
	if err := start(w); err != nil {
		// Something else in the process is profiling (a test, or a debugger).
		http.Error(w, "the process is already being profiled by something else: "+err.Error(), http.StatusConflict)
		return
	}
	sleep(r.Context(), time.Duration(secs)*time.Second)
	stop()
}

func sleep(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func (h *handler) cpu(w http.ResponseWriter, r *http.Request) {
	h.run(w, r, "profile", h.o.Settings.MaxSeconds, func(w http.ResponseWriter) error { return pprof.StartCPUProfile(w) }, pprof.StopCPUProfile)
}

func (h *handler) trace(w http.ResponseWriter, r *http.Request) {
	h.run(w, r, "trace", min(h.o.Settings.MaxSeconds, traceMaxSeconds), func(w http.ResponseWriter) error { return trace.Start(w) }, trace.Stop)
}

// The environment variables a server (when the file does not say) and a Runner read.
const (
	EnabledEnv       = "LAUNCHWAY_PROFILING_ENABLED"
	MaxSecondsEnv    = "LAUNCHWAY_PROFILING_MAX_SECONDS"
	MutexFractionEnv = "LAUNCHWAY_PROFILING_MUTEX_FRACTION"
	BlockRateEnv     = "LAUNCHWAY_PROFILING_BLOCK_RATE"
)

// FromEnv reads the settings from the environment (getenv is os.Getenv in production); unset means the default.
func FromEnv(getenv func(string) string) (Settings, error) {
	s := Defaults()
	if v := getenv(EnabledEnv); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return s, fmt.Errorf("%s must be true or false", EnabledEnv)
		}
		s.Enabled = b
	}
	for _, f := range []struct {
		name string
		to   *int
	}{{MaxSecondsEnv, &s.MaxSeconds}, {MutexFractionEnv, &s.MutexFraction}, {BlockRateEnv, &s.BlockRate}} {
		if v := getenv(f.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return s, fmt.Errorf("%s must be a whole number", f.name)
			}
			*f.to = n
		}
	}
	return s, s.Check()
}
