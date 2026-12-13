package operate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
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

// maxClaimsAJobMayWait is how many claims the servers may make while a job of an ordinary tenant is ready and unclaimed: several
// passes over the thirty Organizations. It does not scale with how many claims a slow machine allowed in the time of the run: it is
// what one job is made to wait by the others.
const maxClaimsAJobMayWait = 1500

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
	ranAt      map[int]int // the claims the servers had made when the job ran
	commitAt   map[int]int // and when its request committed
	tenantOf   map[int]int
	next       atomic.Int64
	progress   chan struct{}
	seed       int
	folder     *Queue
	w          *world
	scopes     []tenancy.Scope
	stop       chan struct{}
	// longCommitted and longRan are the long jobs (a handler that holds no transaction, and so may run again when its server is killed):
	// each that committed must have run at least once.
	longCommitted map[int]bool
	longRan       map[int]int
	// pins counts the runs of the one job that holds a server's only worker until the server is killed; pinStarted closes when it
	// first runs.
	pins       atomic.Int64
	pinStarted chan struct{}
	// cancels end the life of the servers, which is how they are killed.
	cancels map[*Running]context.CancelFunc
	// killedAt is how many claims the servers had made when two of them were killed.
	killedAt int
}

func (s *soak) handler(ctx context.Context, tx tenancy.Tx, lease Lease, payload []byte) error {
	var n int
	if err := json.Unmarshal(payload, &n); err != nil {
		return err
	}
	claims := s.w.obs.roundsNow()["claim"]
	s.mu.Lock()
	s.ran[n]++
	s.ranAt[n] = claims
	s.mu.Unlock()
	select {
	case s.progress <- struct{}{}:
	default:
	}
	// The run's effect is a note in its own transaction: a run on a server that is killed is rolled back with it, so the notes, not the
	// runs, are what says a job was done exactly once.
	return addNote(ctx, tx, lease.Scope, string(payload))
}

// longHandler is a job that takes a little while and holds no transaction.
func (s *soak) longHandler(ctx context.Context, _ Lease, payload []byte) (Record, error) {
	var n int
	if err := json.Unmarshal(payload, &n); err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.longRan[n]++
	s.mu.Unlock()
	select {
	case s.progress <- struct{}{}:
	default:
	}
	return nil, wait.For(ctx, "a long job", 150*time.Millisecond)
}

// pinHandler holds the worker that runs it, for as long as the server lives, the first time it runs: the server it is on is
// saturated until it is killed. The runs after it (by the server that takes the job when the lease of the killed one ends) end at once.
func (s *soak) pinHandler(ctx context.Context, _ Lease, _ []byte) (Record, error) {
	if s.pins.Add(1) > 1 {
		return nil, nil
	}
	close(s.pinStarted)
	<-ctx.Done()
	return nil, ctx.Err()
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
	for n := range s.longCommitted {
		if s.longRan[n] > 0 {
			ran++
		}
	}
	return ran, len(s.committed) + len(s.longCommitted)
}

// kill ends a server's life at once, as a crash does: nothing is handed back, its row stays, and its leases run out.
func (s *soak) kill(ctx context.Context, r *Running) {
	s.cancels[r]()
	for _, task := range r.tasks {
		if err := task.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.w.t.Logf("a killed server's task ended with %v", err)
		}
	}
}

// For a bounded time, random tenants make random requests (some add jobs and commit at once, some stay open for a while, some are
// rolled back) while one, then two, then four servers run (and one more whose only worker is held by a job that does not end), a fold of
// the counts is killed at random moments and an Organization is suspended and resumed again and again; then the saturated server
// and one that holds leases are killed outright, the rest go on, and the rows of the killed are removed. At the end: every committed job ran exactly once, no job of a request that was
// rolled back ran, nothing waited longer than a stated bound, the counts are exact, and no lock timed out or deadlocked. The seed is
// in the log of a failing run.
func TestRandomRequestsServersKilledFoldsAndSuspensionsLoseNoJobAndLeaveTheCountsExact(t *testing.T) {
	phase := 6 * time.Second
	if underRace() {
		phase = 3 * time.Second
	}
	s := &soak{committed: map[int]bool{}, rolledBack: map[int]bool{}, ran: map[int]int{}, ranAt: map[int]int{}, commitAt: map[int]int{}, tenantOf: map[int]int{}, progress: make(chan struct{}, 4096),
		longCommitted: map[int]bool{}, longRan: map[int]int{}, pinStarted: make(chan struct{}), cancels: map[*Running]context.CancelFunc{}}
	w := newWorldIn(t, wall.Pool{MaxConns: 150}, func(w *world) {
		register(t, w, "work", s.handler, KindOptions{})
		for kind, handler := range map[string]LongHandler{"long": s.longHandler, "pin": s.pinHandler} {
			if err := w.reg.RegisterLong(kind, handler, KindOptions{Timeout: time.Minute}); err != nil {
				t.Fatal(err)
			}
		}
	}, func(c *Config) { c.StateClock = nil })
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
	pinned := s.startServers(ctx, 100, 1, 1)[0]
	w.enqueue(w.org("soak-pin"), "pin", 0)
	select {
	case <-s.pinStarted:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	runs := s.startServers(ctx, 0, 1, 6)
	s.folder = runs[0].q
	tasks := s.startDisturbances(ctx)
	s.waitUntil(w, started, phase)
	for i, servers := range []int{1, 2} {
		runs = append(runs, s.startServers(ctx, len(runs), servers, 6)...)
		s.waitUntil(w, started, phase*time.Duration(i+2))
	}
	// The saturated server and the last of the others are killed, the second while its workers hold leases.
	t.Logf("killing the saturated server and one holding %d leases", runs[len(runs)-1].slots.Load())
	s.mu.Lock()
	s.killedAt = w.obs.roundsNow()["claim"]
	s.mu.Unlock()
	s.kill(ctx, pinned)
	s.kill(ctx, runs[len(runs)-1])
	runs = runs[:len(runs)-1]
	s.waitUntil(w, started, phase*4)
	await(ctx, t, "the servers that live to remove the rows of the killed ones", func(ctx context.Context) bool { return serverRowsAt(ctx, t, w) == len(runs) })
	await(ctx, t, "the job that held the killed server's worker to run again on another", func(context.Context) bool { return s.pins.Load() >= 2 })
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

// startServers starts n more servers of the given number of workers, the first named by how many there are; the life of each can be
// ended at once (kill).
func (s *soak) startServers(ctx context.Context, have, n, workers int) []*Running {
	var runs []*Running
	for i := range n {
		q := s.w.another("soak-"+strconv.Itoa(have+i), func(c *Config) {
			c.StateClock = nil
			c.Concurrency = workers
			c.Lease = soakLease
			c.Retry = Retry{Base: 50 * time.Millisecond, Limit: 200 * time.Millisecond}
			c.Tick = 50 * time.Millisecond
			c.PeerEvery = 200 * time.Millisecond
			c.FoldEvery = 200 * time.Millisecond
			c.Hold = 200 * time.Millisecond
			c.Poll = 20 * time.Millisecond
		})
		life, die := context.WithCancel(ctx)
		r, err := q.Start(life)
		if err != nil {
			s.w.t.Fatal(err)
		}
		s.cancels[r] = die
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

// soakLease is the lease of the soak's servers: the time a killed server's claims stay running before a visit may expire them.
const soakLease = 3 * time.Second

// soakStall is how long, by the database's clock, the drain waits for a change before it calls the run stalled. Nothing in the run
// stays the same for longer than one lease and a back-off: a claim of a killed server is expired at the first visit after its lease
// ends and runs again after at most Retry.Limit. A lease that is never reclaimed never changes, so any finite bound catches it; four
// leases leave a loaded machine room for its visits.
const soakStall = 4 * soakLease

// drain lets the servers finish what was committed. Progress is a job that runs or a row that changes state, and the stall is measured
// on the database's clock, never in looks: a look may take no time at all (the progress channel still holds the signals of runs counted
// long before), and the jobs a killed server ran are counted as run while their rows wait out its leases.
func (s *soak) drain(ctx context.Context) {
	lastRan, lastLeft, since := -1, []Stats(nil), databaseTimeAt(ctx, s.w.t, s.w)
	for {
		ran, committed := s.ranAll()
		left := s.left(ctx)
		if ran == committed && slices.Equal(left, make([]Stats, len(left))) {
			return
		}
		now := databaseTimeAt(ctx, s.w.t, s.w)
		switch {
		case ran != lastRan || !slices.Equal(left, lastLeft):
			lastRan, lastLeft, since = ran, left, now
		case now.Sub(since) > soakStall:
			s.w.t.Fatalf("no progress for %v: %d of %d committed jobs have run, left: %s (seed %d)", now.Sub(since), ran, committed, s.leftover(ctx), s.seed)
		}
		s.waitProgress(ctx)
	}
}

// left is what each tenant still has, by state; the age of the oldest ready job is left out, since it changes with time alone.
func (s *soak) left(ctx context.Context) []Stats {
	out := make([]Stats, len(s.scopes))
	for i, sc := range s.scopes {
		out[i] = s.w.statsAt(ctx, sc)
		out[i].OldestReady = 0
	}
	return out
}

// leftover says which tenants still have jobs, and in which states.
func (s *soak) leftover(ctx context.Context) string {
	var out []string
	for i, sc := range s.scopes {
		if st := s.w.statsAt(ctx, sc); st != (Stats{}) {
			out = append(out, fmt.Sprintf("tenant %d %+v", i, st))
		}
	}
	return strings.Join(out, "; ")
}

// verify checks what the run left behind.
func (s *soak) verify(t *testing.T) {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	w := s.w
	// How long a job waited, in claims the servers made meanwhile, not in seconds: a ready job is reached within about one pass over
	// the Organizations that have work (thirty here), so the bound is a few hundred claims, and a job passed over for a stretch
	// of the run would show as thousands.
	// The busy tenant (its own backlog is a queue) and the three that are suspended (the first three, the busy one among them) are left out: a job waits behind the jobs before it
	// in its own Organization, and while its Organization is suspended.
	longest, total := 0, w.obs.roundsNow()["claim"]
	for n := range s.committed {
		// A job that was running on the server that was killed waits for its lease to run out: that is not a wait the round made.
		if s.tenantOf[n] >= 3 && (s.commitAt[n] > s.killedAt || s.ranAt[n] < s.killedAt) {
			longest = max(longest, s.ranAt[n]-s.commitAt[n])
		}
	}
	t.Logf("%d jobs committed, %d rolled back, the longest wait %d claims of the %d the servers made", len(s.committed), len(s.rolledBack), longest, total)
	s.verifyEffects(t)
	if longest > maxClaimsAJobMayWait {
		t.Errorf("a job waited through %d of the %d claims the servers made, more than %d (seed %d)", longest, total, maxClaimsAJobMayWait, s.seed)
	}
	// A server that is killed cannot hand its jobs back ("release job"): its leases run out instead.
	for _, e := range []string{"claim", "wake", "record failure", "fold counts", "stop"} {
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

// verifyEffects checks what the jobs did: each committed job wrote exactly one note, each long one ran, and no job of a request that was
// rolled back ran. The caller holds mu.
func (s *soak) verifyEffects(t *testing.T) {
	t.Helper()
	written := map[string]int{}
	for _, sc := range s.scopes {
		for _, note := range notes(t, sc) {
			written[note.Body]++
		}
	}
	for n := range s.committed {
		if got := written[strconv.Itoa(n)]; got != 1 || s.ran[n] == 0 {
			t.Errorf("job %d wrote %d notes in %d runs, want exactly one note (seed %d)", n, got, s.ran[n], s.seed)
		}
	}
	for n := range s.longCommitted {
		if s.longRan[n] == 0 {
			t.Errorf("long job %d never ran (seed %d)", n, s.seed)
		}
	}
	for n := range s.rolledBack {
		if s.ran[n] != 0 || s.longRan[n] != 0 {
			t.Errorf("job %d of a request that was rolled back ran %d times (seed %d)", n, s.ran[n], s.seed)
		}
	}
}

// enqueueAll adds the jobs of a request: the ordinary ones and, when there is one, a long one.
func (s *soak) enqueueAll(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, jobs []int, long int) error {
	for _, n := range jobs {
		if _, err := s.w.q.Enqueue(ctx, tx, scope, "work", n); err != nil {
			return err
		}
	}
	if long > 0 {
		_, err := s.w.q.Enqueue(ctx, tx, scope, "long", long)
		return err
	}
	return nil
}

// record notes what became of a request's jobs: committed, or rolled back.
func (s *soak) record(tenant int, jobs []int, long int, committed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if committed {
		claims := s.w.obs.roundsNow()["claim"]
		for _, n := range jobs {
			s.committed[n] = true
			s.commitAt[n] = claims
			s.tenantOf[n] = tenant
		}
		if long > 0 {
			s.longCommitted[long] = true
		}
		return
	}
	for _, n := range jobs {
		s.rolledBack[n] = true
	}
	if long > 0 {
		s.rolledBack[long] = true
	}
}

// request is one request of a random tenant: it adds one to three jobs and then commits at once, stays open for a while, or is rolled
// back.
func (s *soak) request(ctx context.Context, rng *prng) error {
	scopes := s.scopes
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
	long := 0
	if rng.IntN(6) == 0 {
		long = int(s.next.Add(1))
	}
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if err := s.enqueueAll(ctx, tx, scope, jobs, long); err != nil {
			return err
		}
		if err := wait.For(ctx, "a request that stays open", time.Duration(hold*8)*time.Millisecond); err != nil {
			return err
		}
		if rollback {
			return errSoakRollback
		}
		return nil
	})
	s.record(tenant, jobs, long, err == nil)
	if err != nil && !errors.Is(err, errSoakRollback) && !errors.Is(err, tenancy.ErrSuspended) && ctx.Err() == nil {
		return err
	}
	return nil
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
