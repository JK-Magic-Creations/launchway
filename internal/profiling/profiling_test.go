package profiling

import (
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"runtime/pprof"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	mu      sync.Mutex
	begins  []Event
	ends    []string
	refused []string
	failBeg error
}

func (r *recorder) begin(e Event) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.failBeg != nil {
		return r.failBeg
	}
	r.begins = append(r.begins, e)
	return nil
}

func (r *recorder) end(_ Event, result string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ends = append(r.ends, result)
}

func (r *recorder) refuse(remote, profile string, count int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.refused = append(r.refused, fmt.Sprintf("%s %s %d", remote, profile, count))
}

func (r *recorder) all() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.begins...)
}

func (r *recorder) results() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.ends...)
}

// noLimit is the defaults without the pause between snapshots, so a test can take several.
func noLimit() Settings {
	s := Defaults()
	s.MinIntervalSeconds = 0
	return s
}

func newHandler(t *testing.T, token string, s Settings, rec *recorder) http.Handler {
	t.Helper()
	return Handler(Options{Token: token, Settings: s, Begin: rec.begin, End: rec.end, Refused: rec.refuse})
}

func get(h http.Handler, path, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func isGzip(t *testing.T, b []byte) {
	t.Helper()
	if len(b) == 0 {
		t.Fatal("empty body")
	}
	zr, err := gzip.NewReader(strings.NewReader(string(b)))
	if err != nil {
		t.Fatalf("not gzip: %v", err)
	}
	if _, err := io.Copy(io.Discard, zr); err != nil {
		t.Fatalf("gzip body unreadable: %v", err)
	}
}

func TestNoTokenConfiguredRefusesEveryProfile(t *testing.T) {
	h := newHandler(t, "", noLimit(), &recorder{})
	for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1", "/debug/pprof/"} {
		for _, tok := range []string{"", "anything"} {
			if w := get(h, p, tok); w.Code != http.StatusForbidden || !strings.Contains(w.Body.String(), "token") {
				t.Errorf("%s with token %q: %d %q, want 403 naming the token", p, tok, w.Code, w.Body.String())
			}
		}
	}
}

func TestWrongOrMissingTokenIsRefused(t *testing.T) {
	rec := &recorder{}
	h := newHandler(t, "right", noLimit(), rec)
	for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/goroutine", "/debug/pprof/allocs", "/debug/pprof/mutex", "/debug/pprof/block", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1"} {
		for _, tok := range []string{"", "wrong", "rightx"} {
			if w := get(h, p, tok); w.Code != http.StatusUnauthorized {
				t.Errorf("%s with token %q: %d, want 401", p, tok, w.Code)
			}
		}
	}
	if n := len(rec.all()); n != 0 {
		t.Errorf("refused requests must not be recorded as taken profiles, got %d events", n)
	}
}

func TestRightTokenReturnsAProfile(t *testing.T) {
	rec := &recorder{}
	h := newHandler(t, "right", noLimit(), rec)
	for _, name := range []string{"heap", "goroutine", "allocs", "mutex", "block"} {
		w := get(h, "/debug/pprof/"+name, "right")
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, w.Code, w.Body.String())
		}
		isGzip(t, w.Body.Bytes())
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: profiles must not be cached", name)
		}
	}
	w := get(h, "/debug/pprof/profile?seconds=1", "right")
	if w.Code != http.StatusOK {
		t.Fatalf("cpu: %d %s", w.Code, w.Body.String())
	}
	isGzip(t, w.Body.Bytes())
	w = get(h, "/debug/pprof/trace?seconds=1", "right")
	if w.Code != http.StatusOK || w.Body.Len() == 0 {
		t.Fatalf("trace: %d, %d bytes", w.Code, w.Body.Len())
	}
	ev := rec.all()
	if len(ev) != 7 || len(rec.results()) != 7 {
		t.Fatalf("want 7 recorded requests, got %d begun and %d ended: %+v", len(ev), len(rec.results()), ev)
	}
	for _, r := range rec.results() {
		if r != "completed" {
			t.Errorf("a profile that was read to the end is recorded as %q", r)
		}
	}
	last := ev[5]
	if last.Profile != "profile" || last.Seconds != 1 || last.Who == "" {
		t.Errorf("cpu event = %+v", last)
	}
}

func TestOverLongDurationIsRefused(t *testing.T) {
	s := Defaults()
	s.MaxSeconds = 5
	h := newHandler(t, "t", s, &recorder{})
	for _, p := range []string{"/debug/pprof/profile?seconds=6", "/debug/pprof/trace?seconds=6", "/debug/pprof/profile?seconds=0", "/debug/pprof/profile?seconds=abc", "/debug/pprof/profile?seconds=-1"} {
		w := get(h, p, "t")
		if w.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", p, w.Code)
		}
	}
	if w := get(h, "/debug/pprof/profile?seconds=6", "t"); !strings.Contains(w.Body.String(), "5") {
		t.Errorf("the refusal must name the limit: %q", w.Body.String())
	}
}

func TestSecondConcurrentCPUProfileIsRefused(t *testing.T) {
	rec := &recorder{}
	h := newHandler(t, "t", noLimit(), rec)
	started := make(chan struct{})
	done := make(chan *httptest.ResponseRecorder)
	go func() {
		close(started)
		done <- get(h, "/debug/pprof/profile?seconds=2", "t")
	}()
	<-started
	// The first request must hold the one slot before the second is sent:
	// otherwise the second can take the slot itself and run to the end.
	for begin := time.Now(); len(rec.all()) == 0; time.Sleep(5 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatal("the first request never began")
		}
	}
	deadline := time.Now().Add(2 * time.Second)
	var second *httptest.ResponseRecorder
	for time.Now().Before(deadline) {
		second = get(h, "/debug/pprof/trace?seconds=1", "t")
		if second.Code == http.StatusConflict {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if second.Code != http.StatusConflict || !strings.Contains(second.Body.String(), "already") {
		t.Fatalf("second request: %d %q, want 409 saying one is already running", second.Code, second.Body.String())
	}
	if first := <-done; first.Code != http.StatusOK {
		t.Fatalf("first request: %d %s", first.Code, first.Body.String())
	}
	if n := len(rec.all()); n != 1 {
		t.Errorf("the refused second request must leave no entry: %d begun", n)
	}
	if w := get(h, "/debug/pprof/profile?seconds=1", "t"); w.Code != http.StatusOK {
		t.Fatalf("after the first ended, a new one must run: %d %s", w.Code, w.Body.String())
	}
}

func TestSwitchedOffIs404(t *testing.T) {
	s := Defaults()
	s.Enabled = false
	h := newHandler(t, "t", s, &recorder{})
	for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/"} {
		if w := get(h, p, "t"); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", p, w.Code)
		}
	}
}

func TestUnknownProfileAndWrongMethod(t *testing.T) {
	h := newHandler(t, "t", noLimit(), &recorder{})
	if w := get(h, "/debug/pprof/cmdline", "t"); w.Code != http.StatusNotFound {
		t.Errorf("cmdline (command line and environment hints) must not be served: %d", w.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/debug/pprof/heap", nil)
	req.Header.Set("Authorization", "Bearer t")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d, want 405", w.Code)
	}
}

func TestIndexListsTheProfiles(t *testing.T) {
	h := newHandler(t, "t", noLimit(), &recorder{})
	w := get(h, "/debug/pprof/", "t")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "heap") || !strings.Contains(w.Body.String(), "profile?seconds=") {
		t.Errorf("index: %d %q", w.Code, w.Body.String())
	}
}

func TestApplyRatesAndValidate(t *testing.T) {
	s := Defaults()
	if s.MutexFraction != 0 || s.BlockRate != 0 {
		t.Fatalf("mutex and block sampling must be off unless set: %+v", s)
	}
	for _, bad := range []Settings{{Enabled: true, MaxSeconds: 0}, {Enabled: true, MaxSeconds: 301}, {Enabled: true, MaxSeconds: 30, MutexFraction: -1}, {Enabled: true, MaxSeconds: 30, BlockRate: -1}, {Enabled: true, MaxSeconds: 30, MinIntervalSeconds: -1}, {Enabled: true, MaxSeconds: 30, MinIntervalSeconds: 3601}} {
		if bad.Check() == nil {
			t.Errorf("%+v must not validate", bad)
		}
	}
	if err := Defaults().Check(); err != nil {
		t.Errorf("defaults: %v", err)
	}
}

func TestFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	s, err := FromEnv(env(nil))
	if err != nil || s != Defaults() {
		t.Fatalf("no variables: %+v, %v", s, err)
	}
	s, err = FromEnv(env(map[string]string{EnabledEnv: "false", MaxSecondsEnv: "10", MutexFractionEnv: "100", BlockRateEnv: "10000"}))
	if err != nil || s.Enabled || s.MaxSeconds != 10 || s.MutexFraction != 100 || s.BlockRate != 10000 {
		t.Fatalf("all variables: %+v, %v", s, err)
	}
	for _, bad := range []map[string]string{{MaxSecondsEnv: "x"}, {MaxSecondsEnv: "0"}, {MutexFractionEnv: "-1"}, {BlockRateEnv: "1.5"}, {EnabledEnv: "maybe"}, {MinIntervalEnv: "-3"}} {
		if _, err := FromEnv(env(bad)); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}

func TestBadEnvironmentValueNamesTheVariable(t *testing.T) {
	for name, v := range map[string]string{MaxSecondsEnv: "301", MutexFractionEnv: "-1", BlockRateEnv: "-1", MinIntervalEnv: "99999", EnabledEnv: "maybe"} {
		_, err := FromEnv(func(k string) string {
			if k == name {
				return v
			}
			return ""
		})
		if err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s=%s: err = %v, want a message naming the variable", name, v, err)
		}
	}
}

func TestBearerSchemeIsCaseInsensitiveAndNeverFromTheQuery(t *testing.T) {
	h := newHandler(t, "right", noLimit(), &recorder{})
	for _, scheme := range []string{"Bearer", "bearer", "BEARER", "bEaReR"} {
		req := httptest.NewRequest(http.MethodGet, "/debug/pprof/heap", nil)
		req.Header.Set("Authorization", scheme+" right")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("scheme %q: %d, want 200", scheme, w.Code)
		}
	}
	for _, hdr := range []string{"Basic right", "Bearer", "right", "Bearer  right"} {
		req := httptest.NewRequest(http.MethodGet, "/debug/pprof/heap", nil)
		req.Header.Set("Authorization", hdr)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("header %q: %d, want 401", hdr, w.Code)
		}
	}
	for _, q := range []string{"/debug/pprof/heap?token=right", "/debug/pprof/heap?access_token=right", "/debug/pprof/heap?Authorization=Bearer+right"} {
		if w := get(h, q, ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s: %d, a token in the query string must never be read", q, w.Code)
		}
	}
}

func TestSlotIsReleasedWhenTheClientDisconnects(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(newHandler(t, "t", noLimit(), rec))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/debug/pprof/profile?seconds=60", nil)
	req.Header.Set("Authorization", "Bearer t")
	errc := make(chan error, 1)
	go func() {
		_, err := http.DefaultClient.Do(req)
		errc <- err
	}()
	time.Sleep(500 * time.Millisecond)
	cancel()
	<-errc
	deadline := time.Now().Add(10 * time.Second)
	for {
		req2, _ := http.NewRequest(http.MethodGet, srv.URL+"/debug/pprof/profile?seconds=1", nil)
		req2.Header.Set("Authorization", "Bearer t")
		resp, err := http.DefaultClient.Do(req2)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("the slot was not released after the client left")
		}
		time.Sleep(100 * time.Millisecond)
	}
	if res := rec.results(); len(res) < 1 || res[0] != "client went away" {
		t.Errorf("results = %v, the first must say the client went away", res)
	}
}

func TestSnapshotsHaveAMinimumInterval(t *testing.T) {
	s := Defaults()
	s.MinIntervalSeconds = 30
	rec := &recorder{}
	h := newHandler(t, "t", s, rec)
	if w := get(h, "/debug/pprof/goroutine", "t"); w.Code != http.StatusOK {
		t.Fatalf("first snapshot: %d", w.Code)
	}
	for _, p := range []string{"heap", "goroutine", "mutex"} {
		w := get(h, "/debug/pprof/"+p, "t")
		ra, err := strconv.Atoi(w.Header().Get("Retry-After"))
		if w.Code != http.StatusTooManyRequests || err != nil || ra < 1 || ra > 30 {
			t.Errorf("%s again: %d, Retry-After %q", p, w.Code, w.Header().Get("Retry-After"))
		}
	}
	if n := len(rec.all()); n != 1 {
		t.Errorf("a refused snapshot must leave no entry: %d begun", n)
	}
	// A CPU profile is not a snapshot: its own rule is the slot.
	if w := get(h, "/debug/pprof/profile?seconds=1", "t"); w.Code != http.StatusOK {
		t.Errorf("cpu profile after a snapshot: %d", w.Code)
	}
}

func TestRefusedRequestsAreLoggedOnceThenSummarised(t *testing.T) {
	rec := &recorder{}
	h := Handler(Options{Token: "right", Settings: noLimit(), Refused: rec.refuse, RefusedEvery: 200 * time.Millisecond})
	for i := 0; i < 50; i++ {
		get(h, "/debug/pprof/heap", "wrong-secret-guess")
	}
	if len(rec.refused) != 1 || !strings.HasSuffix(rec.refused[0], " 1") {
		t.Fatalf("after 50 refusals: %v, want exactly the first logged", rec.refused)
	}
	time.Sleep(250 * time.Millisecond)
	get(h, "/debug/pprof/heap", "wrong-secret-guess")
	if len(rec.refused) != 2 || !strings.HasSuffix(rec.refused[1], " 50") {
		t.Fatalf("after the interval: %v, want one summary counting the 50 since", rec.refused)
	}
	for _, line := range rec.refused {
		if strings.Contains(line, "wrong-secret-guess") || strings.Contains(line, "right") {
			t.Errorf("a refusal line holds a token: %q", line)
		}
	}
}

func TestAuditFailureRefusesTheProfile(t *testing.T) {
	rec := &recorder{failBeg: errors.New("disk full")}
	h := newHandler(t, "t", noLimit(), rec)
	for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1"} {
		w := get(h, p, "t")
		if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "audit") {
			t.Errorf("%s: %d %q, want 503 naming the audit log", p, w.Code, w.Body.String())
		}
		if w.Body.Len() > 0 && strings.HasPrefix(w.Body.String(), "\x1f\x8b") {
			t.Errorf("%s: a profile was written", p)
		}
	}
	if len(rec.results()) != 0 {
		t.Errorf("a refused profile must not be reported as ended: %v", rec.results())
	}
	rec.mu.Lock()
	rec.failBeg = nil
	rec.mu.Unlock()
	if w := get(h, "/debug/pprof/profile?seconds=1", "t"); w.Code != http.StatusOK {
		t.Errorf("the slot must be free after a refusal: %d", w.Code)
	}
}

func TestAProfileThatCannotStartIsReportedAsFailed(t *testing.T) {
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	w := get(newHandler(t, "t", noLimit(), rec), "/debug/pprof/profile?seconds=1", "t")
	pprof.StopCPUProfile()
	if w.Code != http.StatusConflict {
		t.Fatalf("%d, want 409", w.Code)
	}
	if res := rec.results(); len(res) != 1 || !strings.HasPrefix(res[0], "failed: did not start") {
		t.Errorf("results = %v, want one failure saying it did not start", res)
	}
}

type deadlineWriter struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (d *deadlineWriter) SetWriteDeadline(t time.Time) error { d.deadline = t; return nil }

func TestWriteDeadlineIsTheRequestedTimePlusASmallGrace(t *testing.T) {
	h := newHandler(t, "t", noLimit(), &recorder{})
	req := httptest.NewRequest(http.MethodGet, "/debug/pprof/profile?seconds=1", nil)
	req.Header.Set("Authorization", "Bearer t")
	w := &deadlineWriter{ResponseRecorder: httptest.NewRecorder()}
	start := time.Now()
	h.ServeHTTP(w, req)
	if left := w.deadline.Sub(start); left < time.Second || left > 17*time.Second {
		t.Errorf("write deadline is %v after the request, want 1s plus at most 15s", left)
	}
}

func TestApplySetsTheSamplingRates(t *testing.T) {
	prevMutex := runtime.SetMutexProfileFraction(-1)
	defer runtime.SetMutexProfileFraction(prevMutex)
	var block []int
	old := setBlockRate
	setBlockRate = func(n int) { block = append(block, n) }
	defer func() { setBlockRate = old }()

	s := Defaults()
	s.MutexFraction, s.BlockRate = 137, 4242
	s.Apply()
	if got := runtime.SetMutexProfileFraction(-1); got != 137 {
		t.Errorf("mutex fraction = %d, want 137", got)
	}
	if len(block) != 1 || block[0] != 4242 {
		t.Errorf("block rate calls = %v, want [4242]", block)
	}
	s.Enabled = false
	s.MutexFraction = 5
	s.Apply()
	if got := runtime.SetMutexProfileFraction(-1); got != 137 || len(block) != 1 {
		t.Errorf("switched off, Apply must change nothing: mutex %d, block calls %v", got, block)
	}
}

func TestLoopbackAndTheStartRule(t *testing.T) {
	for addr, want := range map[string]bool{"127.0.0.1:9103": true, "127.5.5.5:1": true, "[::1]:9103": true, "localhost:9103": true,
		":9103": false, "0.0.0.0:9103": false, "[::]:9103": false, "10.0.0.5:9103": false, "example.com:9103": false, "nonsense": false} {
		if got := IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
	if Defaults().Listen != "127.0.0.1:9103" || !IsLoopback(Defaults().Listen) {
		t.Errorf("the default address must be loopback: %q", Defaults().Listen)
	}
	if err := CheckListen("0.0.0.0:9103", "", "x"); err == nil || !strings.Contains(err.Error(), LoopbackWords) {
		t.Errorf("open address, no token: %v", err)
	}
	if CheckListen("0.0.0.0:9103", "t", "x") != nil || CheckListen("127.0.0.1:9103", "", "x") != nil {
		t.Error("a token, or loopback, lets it start")
	}
	if CheckListen("nonsense", "t", "x") == nil {
		t.Error("an address that is not host:port must be refused")
	}
}

func TestServeBindsTheAddressAndServesTheRoutes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addr, err := Serve(ctx, "127.0.0.1:0", Options{Token: "t", Settings: noLimit()})
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "http://"+addr+"/debug/pprof/heap", nil)
	req.Header.Set("Authorization", "Bearer t")
	resp, err := http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("%v %v", resp, err)
	}
	resp.Body.Close()
	if resp, err := http.Get("http://" + addr + "/metrics"); err != nil || resp.StatusCode != http.StatusNotFound {
		t.Errorf("only profile routes are served: %v %v", resp, err)
	}
}

func TestBadListenEnvironmentValueNamesTheVariable(t *testing.T) {
	_, err := FromEnv(func(k string) string {
		if k == ListenEnv {
			return "no-port"
		}
		return ""
	})
	if err == nil || !strings.Contains(err.Error(), ListenEnv) {
		t.Errorf("err = %v", err)
	}
}

// A request the token check turned away must not use up anything a real request needs: neither the interval
// between snapshots nor the one CPU slot.
func TestRefusedRequestsUseUpNothing(t *testing.T) {
	s := Defaults()
	s.MinIntervalSeconds = 30
	h := newHandler(t, "right", s, &recorder{})
	for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/goroutine"} {
		if w := get(h, p, "wrong"); w.Code != http.StatusUnauthorized {
			t.Fatalf("%s with a wrong token: %d", p, w.Code)
		}
	}
	if w := get(h, "/debug/pprof/heap", "right"); w.Code != http.StatusOK {
		t.Errorf("a wrong-token request used up the snapshot interval: %d", w.Code)
	}

	// The CPU slot: a wrong-token request that would hold it for a minute must not.
	done := make(chan int)
	go func() { done <- get(h, "/debug/pprof/profile?seconds=60", "wrong").Code }()
	if code := <-done; code != http.StatusUnauthorized {
		t.Fatalf("wrong-token CPU request: %d", code)
	}
	start := time.Now()
	if w := get(h, "/debug/pprof/profile?seconds=1", "right"); w.Code != http.StatusOK || time.Since(start) > 5*time.Second {
		t.Errorf("a wrong-token CPU request held the slot: %d after %v", w.Code, time.Since(start))
	}
}

// A request refused because its start entry could not be written does not use up the interval.
func TestAuditFailureDoesNotUseUpTheSnapshotInterval(t *testing.T) {
	s := Defaults()
	s.MinIntervalSeconds = 30
	rec := &recorder{failBeg: errors.New("disk full")}
	h := newHandler(t, "t", s, rec)
	if w := get(h, "/debug/pprof/heap", "t"); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("with a failing audit log: %d", w.Code)
	}
	rec.mu.Lock()
	rec.failBeg = nil
	rec.mu.Unlock()
	if w := get(h, "/debug/pprof/heap", "t"); w.Code != http.StatusOK {
		t.Errorf("the refused request used up the interval: %d", w.Code)
	}
}

// A token of only blanks is no token.
func TestBlankTokenIsNoToken(t *testing.T) {
	for _, tok := range []string{" ", "\t", " \n "} {
		h := newHandler(t, tok, noLimit(), &recorder{})
		if w := get(h, "/debug/pprof/heap", "x"); w.Code != http.StatusForbidden {
			t.Errorf("token %q: %d, want 403", tok, w.Code)
		}
		if CheckListen("0.0.0.0:9103", tok, "x") == nil {
			t.Errorf("token %q must not let an open listener start", tok)
		}
	}
	if TrimToken("  abc \n") != "abc" {
		t.Error("TrimToken")
	}
}

type panicWriter struct {
	*httptest.ResponseRecorder
	onDeadline bool
	onWrite    bool
}

func (p *panicWriter) SetWriteDeadline(time.Time) error {
	if p.onDeadline {
		panic("deadline")
	}
	return nil
}

func (p *panicWriter) Write(b []byte) (int, error) {
	if p.onWrite {
		panic("write")
	}
	return p.ResponseRecorder.Write(b)
}

func serveRecovering(h http.Handler, w http.ResponseWriter, path string) (recovered any) {
	defer func() { recovered = recover() }()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer t")
	h.ServeHTTP(w, req)
	return nil
}

// Whatever ends a profile, an end entry is written, a started CPU profile is stopped and the slot is freed.
func TestPanicStillWritesTheEndEntryAndFreesTheSlot(t *testing.T) {
	rec := &recorder{}
	h := newHandler(t, "t", noLimit(), rec)

	// A snapshot whose writer panics.
	if serveRecovering(h, &panicWriter{ResponseRecorder: httptest.NewRecorder(), onWrite: true}, "/debug/pprof/heap") == nil {
		t.Fatal("the panic must not be swallowed")
	}
	// A CPU profile that panics before it starts.
	if serveRecovering(h, &panicWriter{ResponseRecorder: httptest.NewRecorder(), onDeadline: true}, "/debug/pprof/profile?seconds=1") == nil {
		t.Fatal("the panic must not be swallowed")
	}
	// A CPU profile that panics after it started: the profile must be stopped.
	old := waitFor
	waitFor = func(context.Context, time.Duration) { panic("while profiling") }
	if serveRecovering(h, httptest.NewRecorder(), "/debug/pprof/profile?seconds=1") == nil {
		t.Fatal("the panic must not be swallowed")
	}
	waitFor = old

	res := rec.results()
	if len(res) != 3 {
		t.Fatalf("want 3 end entries, got %v", res)
	}
	for _, r := range res {
		if r != "failed: panic" {
			t.Errorf("end entry %q, want failed: panic", r)
		}
	}
	if err := pprof.StartCPUProfile(io.Discard); err != nil {
		t.Fatalf("the CPU profile was left running: %v", err)
	}
	pprof.StopCPUProfile()
	if w := get(h, "/debug/pprof/profile?seconds=1", "t"); w.Code != http.StatusOK {
		t.Errorf("the slot was not freed: %d", w.Code)
	}
}

// "localhost" is trusted by name before binding; after binding the real address decides.
func TestServeRefusesAListenerThatIsNotLoopbackAfterBinding(t *testing.T) {
	old := listenOn
	listenOn = func(ctx context.Context, addr string) (net.Listener, error) {
		return (&net.ListenConfig{}).Listen(ctx, "tcp", "0.0.0.0:0") // a name that resolved to every address
	}
	defer func() { listenOn = old }()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := Serve(ctx, "localhost:0", Options{Settings: noLimit()}); err == nil || !strings.Contains(err.Error(), "not a loopback address") {
		t.Fatalf("no token: err = %v, want a refusal", err)
	}
	addr, err := Serve(ctx, "localhost:0", Options{Token: "t", Settings: noLimit()})
	if err != nil {
		t.Fatalf("with a token it may start: %v", err)
	}
	_ = addr
}
