package stationscale

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

var quiet = slog.New(slog.NewTextHandler(io.Discard, nil))

// apiServer is a Kubernetes API that serves only scale subresources, and records every request.
type apiServer struct {
	mu       sync.Mutex
	replicas map[string]int
	calls    []string
	*httptest.Server
}

func newAPIServer(t *testing.T, replicas map[string]int) *apiServer {
	a := &apiServer{replicas: replicas}
	a.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		defer a.mu.Unlock()
		a.calls = append(a.calls, r.Method+" "+r.URL.Path)
		// /apis/apps/v1/namespaces/{ns}/{deployments|statefulsets}/{name}/scale
		p := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if len(p) != 8 || p[7] != "scale" || p[3] != "namespaces" {
			http.NotFound(w, r)
			return
		}
		key := p[4] + "/" + p[5] + "/" + p[6]
		n, ok := a.replicas[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method == http.MethodPut {
			var in struct {
				Spec struct{ Replicas int }
			}
			b, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(b, &in); err != nil {
				t.Errorf("body %q: %v", b, err)
			}
			a.replicas[key], n = in.Spec.Replicas, in.Spec.Replicas
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"kind": "Scale", "apiVersion": "autoscaling/v1",
			"metadata": map[string]any{"name": p[6], "namespace": p[4]}, "spec": map[string]any{"replicas": n}})
	}))
	t.Cleanup(a.Close)
	return a
}

func (a *apiServer) scaler(t *testing.T) *KubeScaler {
	c, err := kubernetes.NewForConfig(&rest.Config{Host: a.URL, ContentConfig: rest.ContentConfig{ContentType: "application/json"}})
	if err != nil {
		t.Fatal(err)
	}
	return NewKubeScaler(c)
}

func TestKubeScalerUsesOnlyTheScaleSubresource(t *testing.T) {
	api := newAPIServer(t, map[string]int{"ci/deployments/stations": 2, "ci/statefulsets/pool-b": 1})
	k := api.scaler(t)
	ctx := context.Background()
	if n, err := k.Replicas(ctx, KindDeployment, "ci", "stations"); err != nil || n != 2 {
		t.Fatalf("Replicas = %d, %v", n, err)
	}
	if err := k.SetReplicas(ctx, KindDeployment, "ci", "stations", 6); err != nil {
		t.Fatal(err)
	}
	if err := k.SetReplicas(ctx, KindStatefulSet, "ci", "pool-b", 3); err != nil {
		t.Fatal(err)
	}
	if api.replicas["ci/deployments/stations"] != 6 || api.replicas["ci/statefulsets/pool-b"] != 3 {
		t.Fatalf("replicas = %v", api.replicas)
	}
	for _, c := range api.calls {
		if !strings.HasSuffix(c, "/scale") {
			t.Fatalf("a request outside the scale subresource: %s", c)
		}
	}
	if err := k.SetReplicas(ctx, KindDeployment, "ci", "missing", 1); err == nil {
		t.Fatal("scaling a workload that does not exist succeeded")
	}
	if _, err := k.Replicas(ctx, "DaemonSet", "ci", "x"); err == nil {
		t.Fatal("an unknown kind was accepted")
	}
}

type fakeSource struct {
	mu    sync.Mutex
	loads map[string]Load
	lead  bool
}

func (f *fakeSource) Loads(context.Context) (map[string]Load, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := map[string]Load{}
	for k, v := range f.loads {
		out[k] = v
	}
	return out, nil
}
func (f *fakeSource) Lead(context.Context) bool { return f.lead }

func (f *fakeSource) set(pool string, l Load) {
	f.mu.Lock()
	f.loads[pool] = l
	f.mu.Unlock()
}

func testConfig() Config {
	return Config{Namespace: "ci", Interval: time.Second, StableWindow: 5 * time.Minute,
		Pools: []Pool{{Name: "default", Kind: KindDeployment, Target: "stations", Min: 2, Max: 10}}}
}

func TestAutoscalerFollowsTheLoad(t *testing.T) {
	api := newAPIServer(t, map[string]int{"ci/deployments/stations": 2})
	src := &fakeSource{loads: map[string]Load{}, lead: true}
	a := New(testConfig(), src, api.scaler(t), quiet)
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return clock }
	ctx := context.Background()
	step := func(d time.Duration) { clock = clock.Add(d); a.Tick(ctx) }

	a.Tick(ctx)
	src.set("default", Load{Queued: 6, Busy: 2})
	step(time.Second)
	if got := api.replicas["ci/deployments/stations"]; got != 8 {
		t.Fatalf("after the burst: %d Stations, want 8 (busy + queued)", got)
	}
	src.set("default", Load{Queued: 0, Busy: 3})
	step(time.Minute)
	if got := api.replicas["ci/deployments/stations"]; got != 8 {
		t.Fatalf("one minute after the burst: %d, want 8 (inside the stable window)", got)
	}
	step(6 * time.Minute)
	if got := api.replicas["ci/deployments/stations"]; got != 3 {
		t.Fatalf("after the window: %d, want 3 (the busy Stations)", got)
	}
	src.set("default", Load{})
	step(6 * time.Minute)
	if got := api.replicas["ci/deployments/stations"]; got != 2 {
		t.Fatalf("idle: %d, want the minimum 2", got)
	}
	st := a.Status()
	if len(st) != 1 || st[0].Current != 2 || st[0].Desired != 2 || st[0].Reason == "" || !st[0].Leader {
		t.Fatalf("status = %+v", st)
	}
}

func TestRestartDoesNotScaleDownAtOnce(t *testing.T) {
	api := newAPIServer(t, map[string]int{"ci/deployments/stations": 9})
	src := &fakeSource{loads: map[string]Load{}, lead: true}
	a := New(testConfig(), src, api.scaler(t), quiet)
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return clock }
	a.Tick(context.Background())
	if got := api.replicas["ci/deployments/stations"]; got != 9 {
		t.Fatalf("a fresh server removed Stations at once: %d", got)
	}
	clock = clock.Add(6 * time.Minute)
	a.Tick(context.Background())
	if got := api.replicas["ci/deployments/stations"]; got != 2 {
		t.Fatalf("after a quiet window: %d, want 2", got)
	}
}

// Two servers share one cluster and one database: both run the loop, only the leader writes, and
// when the lead changes the new leader already holds the window.
func TestSeveralServersOneWriter(t *testing.T) {
	api := newAPIServer(t, map[string]int{"ci/deployments/stations": 2})
	srcA := &fakeSource{loads: map[string]Load{"default": {Queued: 4, Busy: 2}}, lead: true}
	srcB := &fakeSource{loads: map[string]Load{"default": {Queued: 4, Busy: 2}}, lead: false}
	a, b := New(testConfig(), srcA, api.scaler(t), quiet), New(testConfig(), srcB, api.scaler(t), quiet)
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	a.now, b.now = now, now
	ctx := context.Background()
	b.Tick(ctx)
	a.Tick(ctx)
	puts := 0
	for _, c := range api.calls {
		if strings.HasPrefix(c, "PUT") {
			puts++
		}
	}
	if puts != 1 || api.replicas["ci/deployments/stations"] != 6 {
		t.Fatalf("writes = %d, replicas = %v: want exactly one write, to 6", puts, api.replicas)
	}
	if s := b.Status()[0]; s.Leader || s.Desired != 6 {
		t.Fatalf("the follower's status = %+v: it should show the same desired count without being leader", s)
	}
	// The load drops; A dies and B takes over after one quiet window, never sooner.
	srcA.lead, srcB.lead = false, true
	for _, s := range []*fakeSource{srcA, srcB} {
		s.set("default", Load{Busy: 1})
	}
	clock = clock.Add(time.Minute)
	b.Tick(ctx)
	if got := api.replicas["ci/deployments/stations"]; got != 6 {
		t.Fatalf("the new leader scaled down inside the window: %d", got)
	}
	clock = clock.Add(6 * time.Minute)
	b.Tick(ctx)
	if got := api.replicas["ci/deployments/stations"]; got != 2 {
		t.Fatalf("the new leader after the window: %d, want 2", got)
	}
}

func TestAutoscalerReportsErrorsAndChangesNothing(t *testing.T) {
	api := newAPIServer(t, map[string]int{})
	src := &fakeSource{loads: map[string]Load{"default": {Queued: 5}}, lead: true}
	a := New(testConfig(), src, api.scaler(t), quiet)
	a.Tick(context.Background())
	if s := a.Status()[0]; s.Error == "" || !strings.Contains(s.Reason, "nothing is changed") {
		t.Fatalf("status = %+v", s)
	}
}

type countingHandler struct {
	buf strings.Builder
	mu  sync.Mutex
}

func (h *countingHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *countingHandler) Handle(_ context.Context, r slog.Record) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r.Level == slog.LevelWarn {
		h.buf.WriteString("w")
	}
	return nil
}
func (h *countingHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *countingHandler) WithGroup(string) slog.Handler      { return h }

// A refused change is logged, but not on every tick.
func TestRefusedChangeIsLoggedOncePerWindow(t *testing.T) {
	h := &countingHandler{}
	src := &fakeSource{loads: map[string]Load{"default": {Queued: 5}}, lead: true}
	refuse := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Forbidden","message":"scales is forbidden","code":403}`))
			return
		}
		_, _ = w.Write([]byte(`{"kind":"Scale","apiVersion":"autoscaling/v1","metadata":{"name":"stations"},"spec":{"replicas":2}}`))
	}))
	defer refuse.Close()
	c, _ := kubernetes.NewForConfig(&rest.Config{Host: refuse.URL, ContentConfig: rest.ContentConfig{ContentType: "application/json"}})
	a := New(testConfig(), src, NewKubeScaler(c), slog.New(h))
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return clock }
	for i := 0; i < 5; i++ {
		clock = clock.Add(15 * time.Second)
		a.Tick(context.Background())
	}
	if h.buf.String() != "w" {
		t.Fatalf("warnings in the first minute = %d, want 1", len(h.buf.String()))
	}
	if s := a.Status()[0]; s.Error == "" || s.Current != 2 {
		t.Fatalf("status = %+v", s)
	}
	clock = clock.Add(6 * time.Minute)
	a.Tick(context.Background())
	if len(h.buf.String()) != 2 {
		t.Fatalf("warnings after the window = %d, want 2", len(h.buf.String()))
	}
}
