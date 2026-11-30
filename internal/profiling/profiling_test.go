package profiling

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type recorder struct {
	mu     sync.Mutex
	events []Event
}

func (r *recorder) record(e Event) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.events = append(r.events, e)
}

func (r *recorder) all() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

func newHandler(t *testing.T, token string, s Settings, rec *recorder) http.Handler {
	t.Helper()
	return Handler(Options{Token: token, Settings: s, Record: rec.record})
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
	h := newHandler(t, "", Defaults(), &recorder{})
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
	h := newHandler(t, "right", Defaults(), rec)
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
	h := newHandler(t, "right", Defaults(), rec)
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
	if len(ev) != 7 {
		t.Fatalf("want 7 recorded requests, got %d: %+v", len(ev), ev)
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
	h := newHandler(t, "t", Defaults(), &recorder{})
	started := make(chan struct{})
	done := make(chan *httptest.ResponseRecorder)
	go func() {
		close(started)
		done <- get(h, "/debug/pprof/profile?seconds=2", "t")
	}()
	<-started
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
	h := newHandler(t, "t", Defaults(), &recorder{})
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
	h := newHandler(t, "t", Defaults(), &recorder{})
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
	for _, bad := range []Settings{{Enabled: true, MaxSeconds: 0}, {Enabled: true, MaxSeconds: 301}, {Enabled: true, MaxSeconds: 30, MutexFraction: -1}, {Enabled: true, MaxSeconds: 30, BlockRate: -1}} {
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
	for _, bad := range []map[string]string{{MaxSecondsEnv: "x"}, {MaxSecondsEnv: "0"}, {MutexFractionEnv: "-1"}, {BlockRateEnv: "1.5"}, {EnabledEnv: "maybe"}} {
		if _, err := FromEnv(env(bad)); err == nil {
			t.Errorf("%v must be refused", bad)
		}
	}
}
