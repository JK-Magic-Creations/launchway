// Package profiling serves Go profiles of a running process: CPU, heap, allocations, goroutines, lock
// contention and a short execution trace. It is the only package that does, and it never uses net/http/pprof:
// that package registers its routes on the process-wide default mux as a side effect of being imported, which
// is one stray http.ListenAndServe(addr, nil) away from the public port. Here the routes live on a handler
// of their own that Serve puts on a listener of its own: not the API's, and not the metrics listener, which
// binds every address and is reachable by step pods (internal/archtest holds this). The listener is bound to
// the loopback address by default; an operator reaches it with a port-forward or from the host.
//
// What is served is a safe set. A heap profile shows where memory was allocated, never what it holds; a heap
// dump is not offered. The command line (which can hold secrets) and the environment are not served. Text
// forms of the goroutine profile, which print stack arguments, are not served either: only the binary format
// that `go tool pprof` reads.
//
// Access: a profile is refused unless a profiling token is configured and sent as "Authorization: Bearer <token>"
// (the scheme is case-insensitive; a token in the query string is never read); the comparison takes the same time
// whatever the guess. The profiling token is not the metrics token: neither opens the other's routes. CPU profiles and traces have a hard upper bound on their
// duration, and only one of the two runs at a time, so the endpoint cannot be used to load the process.
//
// What a profile can carry. CPU, heap, allocation, mutex and block profiles hold function names, file paths and
// numbers. Goroutine profiles and execution traces can also hold profiler labels: gRPC puts method names in
// them, and an execution trace would carry the names of tracing spans if spans are ever emitted in this process
// (they are not today). Nothing in the product puts a Repository name, a person or a secret into a label; keep
// it so.
package profiling

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net"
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
	// Listen is the address of the profiling listener (default 127.0.0.1:9103, the loopback address). A address
	// that is not a loopback one is refused unless a profiling token is set.
	Listen string
	// MinIntervalSeconds is the least time between two snapshot profiles (heap, allocs, goroutine, mutex, block)
	// on one listener; a snapshot pauses the whole process briefly. 0 is no limit.
	MinIntervalSeconds int
}

// Defaults are on, 60 seconds at most, and no mutex or block sampling: both cost run time while they sample.
func Defaults() Settings {
	return Settings{Enabled: true, MaxSeconds: 60, MinIntervalSeconds: 5, Listen: DefaultListen}
}

// DefaultListen is where profiles are served unless set otherwise: the loopback address only.
const DefaultListen = "127.0.0.1:9103"

// LoopbackWords is in the message that refuses an open listener without a token.
const LoopbackWords = "not a loopback address"

// IsLoopback reports whether an address binds the loopback interface only. An empty host (":9103"), an
// unspecified one (0.0.0.0, ::) and any name but localhost are not.
func IsLoopback(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// TrimToken is a token as it counts everywhere: surrounding blanks and newlines (a Secret file ends in one) are
// not part of it, and a token of only blanks is no token.
func TrimToken(t string) string { return strings.TrimSpace(t) }

// CheckListen refuses an address that is not loopback when no token is set: that listener would be reachable
// from the network with nothing to stop a request but the 403 of a profile route. name is how the caller names
// the setting in the message.
func CheckListen(addr, token, name string) error {
	if _, _, err := net.SplitHostPort(addr); err != nil {
		return fmt.Errorf("%s must be an address such as 127.0.0.1:9103: %w", name, err)
	}
	if !IsLoopback(addr) && TrimToken(token) == "" {
		return fmt.Errorf("%s is %q, which is "+LoopbackWords+", and no profiling token is set (%s): set a token, or use 127.0.0.1 and reach it with a port-forward", name, addr, TokenEnv)
	}
	return nil
}

// MaxMinIntervalSeconds is the highest MinIntervalSeconds.
const MaxMinIntervalSeconds = 3600

// Check validates the settings, naming them as the configuration file does.
func (s Settings) Check() error {
	return s.check("max_seconds", "mutex_fraction", "block_rate", "min_interval_seconds")
}

func (s Settings) check(maxName, mutexName, blockName, intervalName string) error {
	if _, _, err := net.SplitHostPort(s.Listen); err != nil {
		return fmt.Errorf("the profiling listen address must be an address such as 127.0.0.1:9103: %w", err)
	}
	if s.MaxSeconds < 1 || s.MaxSeconds > MaxSecondsLimit {
		return fmt.Errorf("%s must be from 1 to %d seconds", maxName, MaxSecondsLimit)
	}
	if s.MutexFraction < 0 {
		return fmt.Errorf("%s must be 0 (off) or more", mutexName)
	}
	if s.BlockRate < 0 {
		return fmt.Errorf("%s must be 0 (off) or more", blockName)
	}
	if s.MinIntervalSeconds < 0 || s.MinIntervalSeconds > MaxMinIntervalSeconds {
		return fmt.Errorf("%s must be from 0 to %d seconds", intervalName, MaxMinIntervalSeconds)
	}
	return nil
}

// Apply sets the process-wide sampling rates. Call it once at start.
func (s Settings) Apply() {
	if !s.Enabled {
		return
	}
	setMutexFraction(s.MutexFraction)
	setBlockRate(s.BlockRate)
}

// The runtime calls, replaceable by a test: the runtime has no way to read the block rate back.
var (
	setMutexFraction = func(n int) { runtime.SetMutexProfileFraction(n) }
	setBlockRate     = runtime.SetBlockProfileRate
)

// Event is one profile that was taken, for the audit log or the process log.
type Event struct {
	Profile string // heap, profile (CPU), trace and so on
	Seconds int    // 0 for a snapshot
	Who     string // the identity of the token when known, else a fixed label
	Remote  string // the client's address (through a port-forward, the forwarder's)
	// Listener is the profiling listener's own address, so the record says which door was used.
	Listener string
}

// Options are what Handler needs.
type Options struct {
	// Token is the profiling token. Empty: every request is refused with 403.
	Token    string
	Settings Settings
	// Begin is called after the checks and before a profile starts. An error refuses the profile with 503: a
	// server whose audit log cannot be written takes none. Nil: nothing is recorded.
	Begin func(Event) error
	// End is called when a profile that began is over, with "completed", "failed: <reason>" or "client went away".
	End func(Event, string)
	// Refused is called for a request the token check turned away, with the client's address, the route and how
	// many were turned away since the last call. It is called for the first one and then at most once every
	// RefusedEvery, so the log cannot be flooded. It never gets the token that was presented.
	Refused func(remote, profile string, count int)
	// Listener is the address the handler is served on, put in every Event. Serve sets it.
	Listener string
	// RefusedEvery is the shortest time between two Refused calls (default one minute).
	RefusedEvery time.Duration
}

// snapshots are the profiles taken at once, by their runtime/pprof names.
var snapshots = []string{"heap", "allocs", "goroutine", "mutex", "block"}

type handler struct {
	o    Options
	busy sync.Mutex // held for the length of a CPU profile or trace

	mu           sync.Mutex // the three fields below
	lastSnapshot time.Time
	lastRefusal  time.Time
	refusedSince int
}

// writeGrace is how long past the requested time a client has to read a profile before the connection's write
// deadline cuts it. The CPU slot is held for the requested time plus at most this, even by a client that reads nothing.
const writeGrace = 15 * time.Second

// Handler serves the profile routes under Prefix.
func Handler(o Options) http.Handler {
	if o.RefusedEvery <= 0 {
		o.RefusedEvery = time.Minute
	}
	o.Token = TrimToken(o.Token)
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

// listenOn binds; a test replaces it.
var listenOn = func(ctx context.Context, addr string) (net.Listener, error) {
	return (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
}

// waitFor is how a CPU profile or trace is held open; a test replaces it.
var waitFor = sleep

// Serve listens on addr and serves the profile routes until ctx ends; it returns the bound address. The caller
// checks the address with CheckListen first. Each profile sets its own write deadline, so the server's is only
// what a snapshot needs.
func Serve(ctx context.Context, addr string, o Options) (string, error) {
	ln, err := listenOn(ctx, addr)
	if err != nil {
		return "", err
	}
	// "localhost" is trusted by name before binding; what it resolved to is checked after.
	if TrimToken(o.Token) == "" && !IsLoopback(ln.Addr().String()) {
		_ = ln.Close()
		return "", fmt.Errorf("the profiling listener bound %s, which is %s, and no profiling token is set (%s): set a token, or use 127.0.0.1", ln.Addr(), LoopbackWords, TokenEnv)
	}
	o.Listener = ln.Addr().String()
	srv := &http.Server{Handler: Handler(o), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 30 * time.Second}
	go func() {
		<-ctx.Done()
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		defer cancel()
		_ = srv.Shutdown(c)
	}()
	go func() {
		if err := srv.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
			_ = err // a failed profiling listener never stops the product
		}
	}()
	return ln.Addr().String(), nil
}

// bearer returns the token of an "Authorization: Bearer <token>" header; the scheme's case does not matter.
func bearer(header string) (string, bool) {
	scheme, token, ok := strings.Cut(header, " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	return token, true
}

// refused counts a turned-away request and reports it to Refused when the interval allows.
func (h *handler) refused(r *http.Request) {
	if h.o.Refused == nil {
		return
	}
	h.mu.Lock()
	h.refusedSince++
	now := time.Now()
	if !h.lastRefusal.IsZero() && now.Sub(h.lastRefusal) < h.o.RefusedEvery {
		h.mu.Unlock()
		return
	}
	n := h.refusedSince
	h.refusedSince, h.lastRefusal = 0, now
	h.mu.Unlock()
	h.o.Refused(r.RemoteAddr, strings.TrimPrefix(r.URL.Path, Prefix), n)
}

// guard applies, in order: the off switch (404), the token rule, the method.
func (h *handler) guard(next func(http.ResponseWriter, *http.Request)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !h.o.Settings.Enabled {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		if h.o.Token == "" {
			http.Error(w, "profiles are refused because no profiling token is configured; set one to use them (it is not the metrics token)", http.StatusForbidden)
			return
		}
		got, ok := bearer(r.Header.Get("Authorization"))
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(h.o.Token)) != 1 {
			h.refused(r)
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

// begin records the request before the profile starts; false means the profile is refused and answered.
func (h *handler) begin(w http.ResponseWriter, r *http.Request, name string, secs int) (Event, bool) {
	e := Event{Profile: name, Seconds: secs, Who: "profiling token", Remote: r.RemoteAddr, Listener: h.o.Listener}
	if h.o.Begin != nil {
		if err := h.o.Begin(e); err != nil {
			http.Error(w, "the audit log could not record this request, so no profile was taken: "+err.Error(), http.StatusServiceUnavailable)
			return e, false
		}
	}
	return e, true
}

func (h *handler) end(e Event, result string) {
	if h.o.End != nil {
		h.o.End(e, result)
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
		wait, release := h.snapshotWait()
		if wait > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(int((wait+time.Second-1)/time.Second)))
			http.Error(w, fmt.Sprintf("a snapshot profile was taken less than %d seconds ago; each one pauses the process briefly, so try again later", h.o.Settings.MinIntervalSeconds), http.StatusTooManyRequests)
			return
		}
		e, ok := h.begin(w, r, name, 0)
		if !ok {
			release() // a request that was not taken uses up no interval
			return
		}
		done := false
		defer func() {
			if !done { // a panic: the end entry is still written, and the panic goes on
				h.end(e, "failed: panic")
			}
		}()
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.pb.gz"`)
		res := ""
		if err := p.WriteTo(w, 0); err != nil { // debug 0: the binary format, no text with stack arguments
			res = "failed: " + err.Error()
		} else {
			res = result(r)
		}
		done = true
		h.end(e, res)
	}
}

// snapshotWait is how long until another snapshot may be taken, 0 if now; when it is now it reserves the
// interval and returns release, which gives the reservation back (for a request that was then refused).
func (h *handler) snapshotWait() (time.Duration, func()) {
	gap := time.Duration(h.o.Settings.MinIntervalSeconds) * time.Second
	h.mu.Lock()
	defer h.mu.Unlock()
	if left := gap - time.Since(h.lastSnapshot); !h.lastSnapshot.IsZero() && left > 0 {
		return left, func() {}
	}
	prev := h.lastSnapshot
	mine := time.Now()
	h.lastSnapshot = mine
	return 0, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if h.lastSnapshot.Equal(mine) {
			h.lastSnapshot = prev
		}
	}
}

func result(r *http.Request) string {
	if r.Context().Err() != nil {
		return "client went away"
	}
	return "completed"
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

// run takes the one slot, records the request, holds the response open for the duration and ends early if the
// client leaves. The slot is held for the requested seconds plus at most writeGrace, even by a client that reads nothing.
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
	e, ok := h.begin(w, r, name, secs)
	if !ok {
		return
	}
	// Whatever ends this function, a panic included: a started profile is stopped, the end entry is written and the
	// slot (the deferred Unlock above) is freed. The panic itself goes on to the server, which handles it.
	started, done := false, false
	defer func() {
		if started {
			stop()
		}
		if !done {
			h.end(e, "failed: panic")
		}
	}()
	// The listener's write timeout is shorter than a profile: give this response its own, as short as it can be.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Duration(secs)*time.Second + writeGrace))
	w.Header().Set("Content-Type", "application/octet-stream")
	ext := ".pb.gz"
	if name == "trace" {
		ext = ".out"
	}
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+ext+`"`)
	if err := start(w); err != nil {
		// Something else in the process is profiling (a test, or a debugger).
		done = true
		h.end(e, "failed: did not start: "+err.Error())
		http.Error(w, "the process is already being profiled by something else: "+err.Error(), http.StatusConflict)
		return
	}
	started = true
	waitFor(r.Context(), time.Duration(secs)*time.Second)
	started = false
	stop()
	done = true
	h.end(e, result(r))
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
	// MinIntervalEnv is the least time between snapshot profiles, in seconds.
	MinIntervalEnv = "LAUNCHWAY_PROFILING_MIN_INTERVAL_SECONDS"
	// ListenEnv is the address of the profiling listener.
	ListenEnv = "LAUNCHWAY_PROFILING_LISTEN"
	// TokenEnv holds the profiling token (a Secret in the chart). It is not the metrics token.
	TokenEnv = "LAUNCHWAY_PROFILING_TOKEN"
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
	if v := getenv(ListenEnv); v != "" {
		if _, _, err := net.SplitHostPort(v); err != nil {
			return s, fmt.Errorf("%s must be an address such as 127.0.0.1:9103: %w", ListenEnv, err)
		}
		s.Listen = v
	}
	for _, f := range []struct {
		name string
		to   *int
	}{{MaxSecondsEnv, &s.MaxSeconds}, {MutexFractionEnv, &s.MutexFraction}, {BlockRateEnv, &s.BlockRate}, {MinIntervalEnv, &s.MinIntervalSeconds}} {
		if v := getenv(f.name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil {
				return s, fmt.Errorf("%s must be a whole number", f.name)
			}
			*f.to = n
		}
	}
	return s, s.check(MaxSecondsEnv, MutexFractionEnv, BlockRateEnv, MinIntervalEnv)
}
