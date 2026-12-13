package operate

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The absolute figures of the queue, in jobs a second. They are not asserted by `make check` (the tests there count trips to the
// database, which do not depend on how busy the machine is). `make bench-jobs` runs these alone, prints the figures, and fails a
// figure below benchTolerance of the figure recorded in testdata/bench-figures.txt, a generous tolerance for a machine that is not quiet.

// benchTolerance is the share of the recorded figure below which a benchmark fails.
const benchTolerance = 0.3

// baselineOf reads the recorded figure of a benchmark from testdata/bench-figures.txt (a line: name, then jobs a second).
func baselineOf(b *testing.B, name string) float64 {
	b.Helper()
	raw, err := os.ReadFile("testdata/bench-figures.txt")
	if err != nil {
		b.Fatal(err)
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[0] == name {
			v, perr := strconv.ParseFloat(f[1], 64)
			if perr != nil {
				b.Fatal(perr)
			}
			return v
		}
	}
	b.Fatalf("no figure recorded for %s in testdata/bench-figures.txt", name)
	return 0
}

// benchWorld is a cell, a queue and a counting handler for a benchmark.
type benchWorld struct {
	b     *testing.B
	cell  *admin.Cell
	keys  *crypt.Service
	reg   *Registry
	units *work.Checker
	done  atomic.Int64
	all   chan struct{}
	goal  atomic.Int64
	pace  time.Duration
}

func newBenchWorld(b *testing.B, pace time.Duration) *benchWorld {
	b.Helper()
	w := &benchWorld{b: b, reg: NewRegistry(), pace: pace, keys: crypttest.New(b)}
	w.cell, _ = wall.NewCellWith(b, wall.Pool{MaxConns: 160, Participants: []tenancy.Participant{w.keys.Participant()}}, wall.SourceOf(example.Name, example.Migrations()))
	w.units = worktest.Checker(b, w.cell)
	err := w.reg.register("tick", func(ctx context.Context, _ tenancy.Tx, _ Lease, _ []byte) error {
		if w.pace > 0 {
			if werr := wait.For(ctx, "a handler that takes a few milliseconds", w.pace); werr != nil {
				return werr
			}
		}
		if w.done.Add(1) == w.goal.Load() {
			close(w.all)
		}
		return nil
	}, KindOptions{})
	if err != nil {
		b.Fatal(err)
	}
	return w
}

func (w *benchWorld) queue(name string, tune func(c *Config)) *Queue {
	w.b.Helper()
	cfg := Config{Cell: w.cell, Registry: w.reg, Crypt: w.keys, Recorder: recordtest.Memory(), Units: w.units, Clock: clock.NewFake(start), Server: name, Pool: 160, Poll: 5 * time.Millisecond, Tick: 50 * time.Millisecond}
	tune(&cfg)
	q, err := NewQueue(cfg)
	if err != nil {
		w.b.Fatal(err)
	}
	return q
}

func (w *benchWorld) org(slug string) tenancy.Scope {
	w.b.Helper()
	o, err := w.cell.Create(w.b.Context(), admin.CreateParams{Slug: slug})
	if err != nil {
		w.b.Fatal(err)
	}
	scope := admin.OrgScope(o)
	crypttest.Provision(w.b, w.keys, scope)
	return scope
}

func (w *benchWorld) enqueue(q *Queue, scope tenancy.Scope, n int) {
	w.b.Helper()
	payloads := make([]any, n)
	for i := range payloads {
		payloads[i] = i
	}
	err := tenancy.InOrg(w.b.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, eerr := q.EnqueueMany(ctx, tx, scope, "tick", payloads)
		return eerr
	})
	if err != nil {
		w.b.Fatal(err)
	}
}

// run runs the servers until goal jobs have run and reports jobs a second, failing when it is far below the recorded figure.
func (w *benchWorld) run(name string, goal int, servers ...*Queue) {
	w.b.Helper()
	w.done.Store(0)
	w.goal.Store(int64(goal))
	w.all = make(chan struct{})
	var runs []*Running
	w.b.ResetTimer()
	for _, q := range servers {
		r, err := q.Start(w.b.Context())
		if err != nil {
			w.b.Fatal(err)
		}
		runs = append(runs, r)
	}
	<-w.all
	took := w.b.Elapsed()
	for _, r := range runs {
		if err := r.Stop(w.b.Context()); err != nil {
			w.b.Fatal(err)
		}
	}
	rate := float64(goal) / took.Seconds()
	w.b.ReportMetric(rate, "jobs/s")
	if want := baselineOf(w.b, name); rate < benchTolerance*want {
		w.b.Errorf("%s: %.0f jobs a second, recorded %.0f: below %.0f%% of it", name, rate, want, 100*benchTolerance)
	}
}

// One Organization with a large backlog, thirty-two workers.
func BenchmarkBusyOrganization(b *testing.B) {
	w := newBenchWorld(b, 0)
	q := w.queue("bench-busy", func(c *Config) { c.Concurrency = 32 })
	w.enqueue(q, w.org("bench-busy"), 20000)
	w.run("BusyOrganization", 20000, q)
}

// An Organization at a limit of one running job and a handler of three milliseconds, one worker.
func BenchmarkLimitOfOne(b *testing.B) {
	w := newBenchWorld(b, 3*time.Millisecond)
	q := w.queue("bench-one", func(c *Config) { c.Concurrency = 1 })
	scope := w.org("bench-one")
	if err := w.cell.SetLimit(b.Context(), scope.Organization(), tenancy.LimitRunningJobs, 1); err != nil {
		b.Fatal(err)
	}
	w.enqueue(q, scope, 300)
	w.run("LimitOfOne", 300, q)
}

// Three hundred small Organizations of ten jobs, thirty-two workers over one server and over eight.
func BenchmarkSmallOrganizations(b *testing.B) {
	for _, servers := range []int{1, 8} {
		b.Run("servers="+strconv.Itoa(servers), func(b *testing.B) {
			w := newBenchWorld(b, 0)
			var qs []*Queue
			for i := range servers {
				qs = append(qs, w.queue("bench-small-"+strconv.Itoa(i), func(c *Config) {
					c.Concurrency = 32 / servers
					c.PeerEvery = 100 * time.Millisecond
				}))
			}
			for i := range 300 {
				w.enqueue(qs[0], w.org("bench-small-org-"+strconv.Itoa(i)), 10)
			}
			w.run("SmallOrganizationsServers"+strconv.Itoa(servers), 3000, qs...)
		})
	}
}
