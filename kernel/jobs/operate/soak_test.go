package operate

import (
	"context"
	"encoding/json"
	"errors"
	"runtime/debug"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// prng is a small deterministic generator (a linear congruential one): the same seed gives the same choices, which is what a failing
// run needs, and nothing here is secret.
type prng struct{ state int }

func newPRNG(seed, stream int) *prng { return &prng{state: seed + stream*7919} }

// IntN is a number from 0 up to but not including n.
func (p *prng) IntN(n int) int {
	p.state = p.state*6364136223846793005 + 1442695040888963407
	return (p.state >> 20 & 0x3fffffff) % n
}

var errSoakRollback = errors.New("the request was rolled back")

// underRace says the test binary was built with the race detector, which makes everything several times slower.
func underRace() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}
	return false
}

// soak is the state of one run of the soak test: what was committed, what was rolled back and what ran.
type soak struct {
	mu         sync.Mutex
	committed  map[int]bool
	rolledBack map[int]bool
	ran        map[int]int
	next       atomic.Int64
	progress   chan struct{}
	seed       int
	folder     *Queue
	w          *world
	scopes     []tenancy.Scope
	stop       chan struct{}
}

func (s *soak) handler(_ context.Context, _ tenancy.Tx, _ Lease, payload []byte) error {
	var n int
	if err := json.Unmarshal(payload, &n); err != nil {
		return err
	}
	s.mu.Lock()
	s.ran[n]++
	s.mu.Unlock()
	select {
	case s.progress <- struct{}{}:
	default:
	}
	return nil
}

// ranAll says how many of the committed jobs have run.
func (s *soak) ranAll() (ran, committed int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n := range s.committed {
		if s.ran[n] > 0 {
			ran++
		}
	}
	return ran, len(s.committed)
}

// For a bounded time, random tenants make random requests (some add jobs and commit at once, some stay open for a while, some are
// rolled back) while one, then two, then four servers run, a fold of the counts is killed at random moments and an
// Organization is suspended and resumed again and again. At the end: every committed job ran exactly once, no job of a request that was
// rolled back ran, nothing waited longer than a stated bound, the counts are exact, and no lock timed out or deadlocked. The seed is
// in the log of a failing run.
func TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact(t *testing.T) {
	phase := 6 * time.Second
	if underRace() {
		phase = 3 * time.Second
	}
	s := &soak{committed: map[int]bool{}, rolledBack: map[int]bool{}, ran: map[int]int{}, progress: make(chan struct{}, 4096)}
	w := newWorldIn(t, wall.Pool{MaxConns: 150}, func(w *world) { register(t, w, "work", s.handler, KindOptions{}) }, func(c *Config) { c.StateClock = nil })
	ctx := t.Context()
	s.seed = int(databaseTime(t, w).UnixNano())
	t.Logf("seed %d", s.seed)
	s.w = w
	for i := range 30 {
		s.scopes = append(s.scopes, w.org("soak-"+strconv.Itoa(i)))
	}
	s.stop = make(chan struct{})
	started := databaseTime(t, w)
	// One server, then two, then four. The folds that are killed are the first server's: a fold of the same part of the round by a
	// second queue of its own is not a state the servers are ever in.
	runs := s.startServers(ctx, 0, 1)
	s.folder = runs[0].q
	tasks := s.startDisturbances(ctx)
	s.waitUntil(w, started, phase)
	for i, servers := range []int{1, 2} {
		runs = append(runs, s.startServers(ctx, len(runs), servers)...)
		s.waitUntil(w, started, phase*time.Duration(i+2))
	}
	close(s.stop)
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	s.drain(ctx)
	for _, r := range runs {
		if err := r.Stop(ctx); err != nil {
			t.Fatal(err)
		}
	}
	s.verify(t)
}

// startServers starts n more servers, the first named by how many there are.
func (s *soak) startServers(ctx context.Context, have, n int) []*Running {
	var runs []*Running
	for i := range n {
		q := s.w.another("soak-"+strconv.Itoa(have+i), func(c *Config) {
			c.StateClock = nil
			c.Concurrency = 6
			c.Tick = 50 * time.Millisecond
			c.PeerEvery = 200 * time.Millisecond
			c.FoldEvery = 200 * time.Millisecond
			c.Hold = 200 * time.Millisecond
			c.Poll = 20 * time.Millisecond
		})
		r, err := q.Start(ctx)
		if err != nil {
			s.w.t.Fatal(err)
		}
		runs = append(runs, r)
	}
	return runs
}

// startDisturbances starts the requests, the folds that are killed and the suspensions, which go on until stop is closed.
func (s *soak) startDisturbances(ctx context.Context) []*spawn.Task {
	var tasks []*spawn.Task
	for r := range 6 {
		rng := newPRNG(s.seed, r)
		tasks = append(tasks, spawn.Go(ctx, "request", func(ctx context.Context) error {
			for s.running() {
				if err := s.request(ctx, rng); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	tasks = append(tasks, spawn.Go(ctx, "killer", s.killFolds))
	tasks = append(tasks, spawn.Go(ctx, "suspender", s.suspend))
	return tasks
}

// running says the run has not been told to stop.
func (s *soak) running() bool {
	select {
	case <-s.stop:
		return false
	default:
		return true
	}
}

// pause waits the given time, and says false when the context ended.
func pause(ctx context.Context, reason string, d time.Duration) bool {
	return wait.For(ctx, reason, d) == nil
}

// killFolds folds the counts and cancels the fold after a random time, again and again.
func (s *soak) killFolds(ctx context.Context) error {
	rng := newPRNG(s.seed, 100)
	for s.running() {
		fctx, kill := context.WithCancel(ctx)
		folding := spawn.Go(fctx, "fold", func(fctx context.Context) error {
			_, _, err := s.folder.FoldUntil(fctx, time.Minute)
			return err
		})
		alive := pause(ctx, "a fold that is killed", time.Duration(1+rng.IntN(40))*time.Millisecond)
		kill()
		if err := folding.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			s.w.t.Logf("a killed fold ended with %v", err)
		}
		if !alive {
			return nil
		}
	}
	return nil
}

// suspend suspends one of the first three Organizations for a random time and resumes it, again and again.
func (s *soak) suspend(ctx context.Context) error {
	rng := newPRNG(s.seed, 200)
	for s.running() {
		o := s.scopes[rng.IntN(3)].Organization().ID()
		if _, err := s.w.cell.Suspend(ctx, o); err != nil {
			return err
		}
		pause(ctx, "a suspension", time.Duration(20+rng.IntN(150))*time.Millisecond)
		if _, err := s.w.cell.Resume(ctx, o); err != nil {
			return err
		}
		if !pause(ctx, "the time between suspensions", time.Duration(50+rng.IntN(200))*time.Millisecond) {
			return nil
		}
	}
	return nil
}

// drain lets the servers finish what was committed, and fails the test if they do not within a minute.
func (s *soak) drain(ctx context.Context) {
	from := databaseTimeAt(ctx, s.w.t, s.w)
	for {
		ran, committed := s.ranAll()
		if ran == committed {
			return
		}
		if databaseTimeAt(ctx, s.w.t, s.w).Sub(from) > 60*time.Second {
			s.w.t.Fatalf("after 60 seconds %d of %d committed jobs have run (seed %d)", ran, committed, s.seed)
		}
		s.waitProgress(ctx)
	}
}

// verify checks what the run left behind.
func (s *soak) verify(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.w
	t.Logf("%d jobs committed, %d rolled back, longest wait %s", len(s.committed), len(s.rolledBack), w.obs.longestWait)
	for n := range s.committed {
		if s.ran[n] != 1 {
			t.Errorf("job %d ran %d times (seed %d)", n, s.ran[n], s.seed)
		}
	}
	for n := range s.rolledBack {
		if s.ran[n] != 0 {
			t.Errorf("job %d of a request that was rolled back ran %d times (seed %d)", n, s.ran[n], s.seed)
		}
	}
	if w.obs.longestWait > 20*time.Second {
		t.Errorf("a job was ready for %s before it was claimed (seed %d)", w.obs.longestWait, s.seed)
	}
	for _, e := range []string{"claim", "wake", "record failure", "release job", "fold counts", "stop"} {
		if n := w.obs.errors(e); n != 0 {
			t.Errorf("%d errors of %q (seed %d): %v", n, e, s.seed, w.obs.texts(e))
		}
	}
	for _, sc := range s.scopes {
		if st := w.stats(sc); st != (Stats{}) {
			t.Errorf("%s has %+v left (seed %d)", sc.Organization().Slug(), st, s.seed)
		}
	}
	checkCounts(t, w, s.scopes...)
}

// request is one request of a random tenant: it adds one to three jobs and then commits at once, stays open for a while, or is rolled
// back.
func (s *soak) request(ctx context.Context, rng *prng) error {
	scopes, w := s.scopes, s.w
	tenant := 0
	if rng.IntN(2) == 0 {
		tenant = rng.IntN(len(scopes))
	}
	scope := scopes[tenant]
	jobs := make([]int, 1+rng.IntN(3))
	for i := range jobs {
		jobs[i] = int(s.next.Add(1))
	}
	hold, rollback := rng.IntN(5), rng.IntN(5) == 0
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for _, n := range jobs {
			if _, err := w.q.Enqueue(ctx, tx, scope, "work", n); err != nil {
				return err
			}
		}
		if err := wait.For(ctx, "a request that stays open", time.Duration(hold*8)*time.Millisecond); err != nil {
			return err
		}
		if rollback {
			return errSoakRollback
		}
		return nil
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		for _, n := range jobs {
			s.committed[n] = true
		}
		return nil
	}
	for _, n := range jobs {
		s.rolledBack[n] = true
	}
	if errors.Is(err, errSoakRollback) || errors.Is(err, tenancy.ErrSuspended) || ctx.Err() != nil {
		return nil
	}
	return err
}

// waitProgress waits for one job to run, or a moment.
func (s *soak) waitProgress(ctx context.Context) {
	waitCtx, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	select {
	case <-s.progress:
	case <-waitCtx.Done():
	}
}

// waitUntil lets the run go on until the database's clock says the given time has passed since the start.
func (s *soak) waitUntil(w *world, started time.Time, d time.Duration) {
	w.t.Helper()
	for databaseTime(w.t, w).Sub(started) < d {
		s.waitProgress(w.t.Context())
	}
}
