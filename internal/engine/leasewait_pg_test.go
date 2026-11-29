package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/accept"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

var wakeFeatures = FeatureArtifacts + " " + FeatureCoverage + " " + FeatureCache

func station(id string) RunnerInfo {
	return RunnerInfo{Scope: testScope, ID: id, Features: wakeFeatures}
}

// poll runs Lease in the background and delivers its answer.
func poll(e *Engine, r RunnerInfo, wait time.Duration) <-chan *Job {
	got := make(chan *Job, 1)
	go func() {
		j, _ := e.Lease(context.Background(), r, wait)
		got <- j
	}()
	return got
}

func within(t *testing.T, got <-chan *Job, d time.Duration, what string) *Job {
	t.Helper()
	select {
	case j := <-got:
		if j == nil {
			t.Fatalf("%s: no step", what)
		}
		return j
	case <-time.After(d):
		t.Fatalf("%s: nothing within %s", what, d)
	}
	return nil
}

// Busy Stations with free slots sit at the front of a group and refuse new runs; the idle one at
// the back must still get the step within about a sweep.
func TestIdleStationIsFoundAmongBusyOnes(t *testing.T) {
	e, _ := newEngine(t)
	const busy = 10
	for i := 0; i < busy; i++ {
		create(t, e, wakeStep, Trigger{})
		if j := mustLease(t, e, station(fmt.Sprintf("busy%d", i))); j == nil {
			t.Fatal("no lease")
		}
	}
	for i := 0; i < busy; i++ {
		poll(e, station(fmt.Sprintf("busy%d", i)), 30*time.Second)
	}
	idle := poll(e, station("idle"), 30*time.Second)
	waitingCount(t, e, busy+1)
	start := time.Now()
	create(t, e, wakeStep, Trigger{})
	j := within(t, idle, 4*time.Second, "the idle runner")
	t.Logf("found after %s (%s)", time.Since(start), j.StepID)
}

// A woken Station whose client goes away hands the wake to another.
func TestWakeOfAGoneStationIsPassedOn(t *testing.T) {
	e, _ := newEngine(t)
	a, b := register(e, station("a")), register(e, station("b"))
	e.wakeLeases(&wakeHint{Project: "demo", N: 1})
	if got := wokenOf(e, a, b); !got[0] || got[1] {
		t.Fatalf("woken %v", got)
	}
	e.leases.remove(e, a)
	if got := wokenOf(e, b); !got[0] {
		t.Fatal("the wake was lost with the runner that went away")
	}
}

// A Station that just found nothing is not the one asked next.
func TestPassOnSkipsTheOneThatLooked(t *testing.T) {
	e, _ := newEngine(t)
	a := register(e, station("a"))
	e.leases.foundNothing(e, a, leaseTicket{&wakeHint{Project: "demo", N: 1}, 2}, true)
	if wokenOf(e, a)[0] {
		t.Fatal("the runner was asked again at once")
	}
}

// An accept: section too long for the runners table still tells groups apart.
func TestLongAcceptSectionsAreNotGroupedTogether(t *testing.T) {
	long := func(p string) RunnerInfo {
		var ps []string
		for i := 0; i < 2000; i++ {
			ps = append(ps, fmt.Sprintf("%s-project-%d", p, i))
		}
		return RunnerInfo{Scope: testScope, ID: p, Accept: &accept.Config{Projects: ps}}
	}
	if leaseSignature(long("a")) == leaseSignature(long("b")) {
		t.Fatal("two different accept sections share a group")
	}
	r1 := RunnerInfo{Scope: testScope, ID: "1", Labels: []string{"x", "y"}, Features: "a b"}
	r2 := RunnerInfo{Scope: testScope, ID: "2", Labels: []string{"y", "x"}, Features: "b a"}
	if leaseSignature(r1) != leaseSignature(r2) {
		t.Fatal("the order of labels and features splits a group")
	}
}

// The sweep does nothing when no step is queued.
func TestSweepFactsSeeAnEmptyQueue(t *testing.T) {
	e, _ := newEngine(t)
	if _, queued := e.sweepFacts(); queued {
		t.Fatal("a queue with nothing in it")
	}
	create(t, e, wakeStep, Trigger{})
	busy, queued := e.sweepFacts()
	if !queued || len(busy) != 0 {
		t.Fatalf("%v %v", busy, queued)
	}
	create(t, e, wakeStep, Trigger{})
	mustLease(t, e, station("w"))
	if busy, _ = e.sweepFacts(); !busy["w"] {
		t.Fatalf("the runner holding a lease is not busy: %v", busy)
	}
}

// A note from an older server has no hint: one Station of each kind looks.
func TestNoteWithoutHintWakesOnePerKind(t *testing.T) {
	e, _ := newEngine(t)
	a1, a2, b := register(e, RunnerInfo{Scope: testScope, ID: "a1", Features: "a"}), register(e, RunnerInfo{Scope: testScope, ID: "a2", Features: "a"}), register(e, RunnerInfo{Scope: testScope, ID: "b", Features: "b"})
	e.handleNote(note{Kind: noteRun, Run: "r", Queued: true})
	if got := wokenOf(e, a1, a2, b); !got[0] || got[1] || !got[2] {
		t.Fatalf("woken %v", got)
	}
}

// A large hint is dropped, not sent: a note must stay inside PostgreSQL's 8000 bytes.
func TestLargeHintFitsTheNotifyLimit(t *testing.T) {
	h := &wakeHint{Project: "p", Event: "push", N: 3}
	for i := 0; i < 400; i++ {
		h.Labels = append(h.Labels, fmt.Sprintf("label-number-%d", i))
	}
	n := note{Kind: noteRun, Run: "run_x", Queued: true, Hint: h}
	for i := 0; i < 300; i++ {
		n.Steps = append(n.Steps, fmt.Sprintf("step-%d", i))
	}
	full, _ := json.Marshal(note{Kind: noteRun, Run: "run_x", Queued: true, Hint: h})
	t.Logf("a hint of 400 labels makes a note of %d bytes; the limit is 8000, and notes over %d lose their hint", len(full), maxNoteBytes)
	data, err := fitNote(n)
	if err != nil || len(data) > maxNoteBytes {
		t.Fatalf("%d bytes, %v", len(data), err)
	}
	if strings.Contains(string(data), `"hint"`) {
		t.Fatal("the oversize hint was sent")
	}
	small, _ := fitNote(note{Kind: noteRun, Run: "run_x", Queued: true, Hint: &wakeHint{Project: "p", N: 1}})
	if !strings.Contains(string(small), `"hint"`) {
		t.Fatal("a small hint was dropped")
	}
}

func needPostgres(t *testing.T) {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("needs PostgreSQL: set " + testdb.EnvVar)
	}
}

func twoEngines(t *testing.T) (one, two *Engine, addr string) {
	t.Helper()
	needPostgres(t)
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr = testdb.New(t)
	one, two = open(t, addr, clk), open(t, addr, clk)
	t.Cleanup(func() { one.Close(); two.Close() })
	return
}

// Stations split across two servers all get steps queued on either.
func TestStationsSplitAcrossTwoServers(t *testing.T) {
	one, two, _ := twoEngines(t)
	var gots []<-chan *Job
	for i := 0; i < 3; i++ {
		gots = append(gots, poll(one, station(fmt.Sprintf("one%d", i)), 20*time.Second), poll(two, station(fmt.Sprintf("two%d", i)), 20*time.Second))
	}
	waitingCount(t, one, 3)
	waitingCount(t, two, 3)
	start := time.Now()
	for i := 0; i < 6; i++ {
		create(t, []*Engine{one, two}[i%2], wakeStep, Trigger{})
	}
	for i, g := range gots {
		within(t, g, 8*time.Second, fmt.Sprintf("Runner %d", i))
	}
	t.Logf("six steps taken in %s", time.Since(start))
}

// The holder of a run waits on one server and the step is queued on the other.
func TestHeldRunWhoseHolderIsOnTheOtherServer(t *testing.T) {
	one, two, _ := twoEngines(t)
	create(t, one, fanOut, Trigger{})
	holder := station("holder")
	a := mustLease(t, two, holder)
	_ = poll(two, station("bystander"), 20*time.Second)
	waitingCount(t, two, 1)
	got := poll(two, holder, 20*time.Second)
	waitingCount(t, two, 2)
	start := time.Now()
	ok(t, one, a, nil) // queues b and c, on the other server
	j := within(t, got, 1500*time.Millisecond, "the holder")
	t.Logf("the holder was woken after %s (%s)", time.Since(start), j.StepID)
}

// NOTIFY does not survive a lost connection: when it is back, one Station of each kind looks.
func TestDroppedListenConnectionIsMadeUpFor(t *testing.T) {
	needPostgres(t)
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)
	via, proxy := testdb.ThroughProxy(t, addr)
	one, two := open(t, addr, clk), open(t, via, clk)
	t.Cleanup(func() { one.Close(); two.Close() })
	got := poll(two, station("s"), 30*time.Second)
	waitingCount(t, two, 1)
	proxy.SetDown(true)
	create(t, one, wakeStep, Trigger{}) // announced while the other server cannot hear
	time.Sleep(300 * time.Millisecond)
	proxy.SetDown(false)
	within(t, got, 20*time.Second, "the runner after the connection came back")
}

// A deploy step queued on one server wakes the deploy poll of another.
func TestDeployStepQueuedOnTheOtherServer(t *testing.T) {
	needPostgres(t)
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)
	one, two := openDeploy(t, addr, clk, prodEnv), openDeploy(t, addr, clk, prodEnv)
	got := make(chan *Job, 1)
	go func() {
		j, _ := two.LeaseDeploy(context.Background(), deployer, deployer.Targets, 20*time.Second)
		got <- j
	}()
	time.Sleep(500 * time.Millisecond)
	run := createShop(t, one, shopPipeline, 1)
	start := time.Now()
	build(t, one, run, "v1")
	within(t, got, 1500*time.Millisecond, "the deploy poll")
	t.Logf("deploy poll woken after %s", time.Since(start))
}
