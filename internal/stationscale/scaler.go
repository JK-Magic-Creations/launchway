package stationscale

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/metrics"
)

// Pool is one Station pool the autoscaler looks after.
type Pool struct {
	Name   string // the Station pool's name ("default" for the shared one)
	Kind   string // Deployment or StatefulSet
	Target string // the workload's name
	Min    int
	Max    int
	// Concurrency is the steps one Station takes at once (default 1).
	Concurrency int
}

// Config is how the autoscaler runs.
type Config struct {
	Namespace    string
	Interval     time.Duration
	StableWindow time.Duration
	Pools        []Pool
}

// Load is what the engine knows of one pool.
type Load struct{ Queued, Busy, Leases int }

// Source reads the engine's view of the pools and says whether this server leads.
type Source interface {
	// Loads returns the load by pool name; a pool absent from it has none.
	Loads(ctx context.Context) (map[string]Load, error)
	// Lead reports whether this server is the one that changes replica counts now.
	Lead(ctx context.Context) bool
}

// Status is what the API shows of one pool's scaling.
type Status struct {
	Pool    string    `json:"pool"`
	Target  string    `json:"target"`
	Kind    string    `json:"kind"`
	Min     int       `json:"min"`
	Max     int       `json:"max"`
	Current int       `json:"current"`
	Desired int       `json:"desired"`
	Queued  int       `json:"queued"`
	Busy    int       `json:"busy"`
	Reason  string    `json:"reason"`
	Leader  bool      `json:"leader"` // this server is the one that changes the count
	Error   string    `json:"error,omitempty"`
	At      time.Time `json:"updated_at"`
}

// Autoscaler runs the loop. Every server runs it and keeps the same window, so a server that takes
// over as leader already knows how long the pool has been quiet; only the leader writes.
type Autoscaler struct {
	cfg    Config
	src    Source
	kube   Scaler
	log    *slog.Logger
	now    func() time.Time
	mu     sync.Mutex
	status map[string]Status
	window map[string]*Window
	warned map[string]time.Time // when each pool last logged a warning (Tick only)
}

// New makes an autoscaler. It does nothing until Run.
func New(cfg Config, src Source, kube Scaler, log *slog.Logger) *Autoscaler {
	a := &Autoscaler{cfg: cfg, src: src, kube: kube, log: log, now: time.Now, status: map[string]Status{}, window: map[string]*Window{}, warned: map[string]time.Time{}}
	for _, p := range cfg.Pools {
		a.window[p.Name] = &Window{Span: cfg.StableWindow}
	}
	return a
}

// Run ticks until ctx ends.
func (a *Autoscaler) Run(ctx context.Context) {
	t := time.NewTicker(a.cfg.Interval)
	defer t.Stop()
	for {
		a.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Status lists the pools' latest status, in the order they were configured.
func (a *Autoscaler) Status() []Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make([]Status, 0, len(a.cfg.Pools))
	for _, p := range a.cfg.Pools {
		if s, ok := a.status[p.Name]; ok {
			out = append(out, s)
		} else {
			out = append(out, Status{Pool: p.Name, Target: p.Target, Kind: p.Kind, Min: p.Min, Max: p.Max, Reason: "not read yet"})
		}
	}
	return out
}

// Tick makes one round over every pool.
func (a *Autoscaler) Tick(ctx context.Context) {
	loads, err := a.src.Loads(ctx)
	lead := a.src.Lead(ctx)
	for _, p := range a.cfg.Pools {
		a.tickPool(ctx, p, loads, lead, err)
	}
}

func (a *Autoscaler) tickPool(ctx context.Context, p Pool, loads map[string]Load, lead bool, loadErr error) {
	st := Status{Pool: p.Name, Target: p.Target, Kind: p.Kind, Min: p.Min, Max: p.Max, Leader: lead, At: a.now()}
	defer func() {
		a.mu.Lock()
		a.status[p.Name] = st
		a.mu.Unlock()
		metrics.StationsDesired.Set(float64(st.Desired), p.Name)
		metrics.StationsReplicas.Set(float64(st.Current), p.Name)
	}()
	cur, err := a.kube.Replicas(ctx, p.Kind, a.cfg.Namespace, p.Target)
	if err != nil {
		st.Error, st.Reason = err.Error(), "the replica count could not be read; nothing is changed"
		a.warn(p, "could not read the replica count of the Station workload", err)
		return
	}
	st.Current, st.Desired = cur, cur
	if loadErr != nil {
		st.Error, st.Reason = loadErr.Error(), "the queue could not be read; nothing is changed"
		return
	}
	l := loads[p.Name]
	st.Queued, st.Busy = l.Queued, l.Busy
	if w := a.window[p.Name]; len(w.samples) == 0 {
		// A server that has just started knows nothing of the last window: take the count it finds as
		// the first sample, so a restart never removes Stations at once.
		w.Add(a.now(), cur)
	}
	peak := a.window[p.Name].Add(a.now(), Want(l.Queued, l.Busy, l.Leases, p.Concurrency, p.Min, p.Max))
	d := Decide(Input{Queued: l.Queued, Busy: l.Busy, Leases: l.Leases, Concurrency: p.Concurrency, Current: cur, Min: p.Min, Max: p.Max, Peak: peak})
	st.Desired, st.Reason = d.Desired, d.Reason
	if d.Desired == cur {
		return
	}
	if !lead {
		st.Reason += " (another server makes the change)"
		return
	}
	if err := a.kube.SetReplicas(ctx, p.Kind, a.cfg.Namespace, p.Target, d.Desired); err != nil {
		st.Error, st.Reason = err.Error(), fmt.Sprintf("the change to %d Stations was refused: %v", d.Desired, err)
		a.warn(p, "Kubernetes refused the change to the Station count; check the Role of the server's service account", err, "wanted", d.Desired)
		return
	}
	dir := "up"
	if d.Desired < cur {
		dir = "down"
	}
	metrics.StationScalings.Inc(p.Name, dir)
	st.Current = d.Desired
	a.log.Info("Station pool scaled", "pool", p.Name, "target", p.Target, "from", cur, "to", d.Desired, "queued", l.Queued, "busy", l.Busy)
}

// warnEvery is the least time between two warnings about the same pool.
const warnEvery = 5 * time.Minute

// warn logs a problem with a pool, at most once every warnEvery: a refusal repeats every tick.
func (a *Autoscaler) warn(p Pool, msg string, err error, more ...any) {
	if last, ok := a.warned[p.Name]; ok && a.now().Sub(last) < warnEvery {
		return
	}
	a.warned[p.Name] = a.now()
	a.log.Warn(msg, append([]any{"pool", p.Name, "target", p.Target, "kind", p.Kind, "err", err}, more...)...)
}
