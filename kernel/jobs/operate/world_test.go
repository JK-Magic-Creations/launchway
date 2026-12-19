package operate

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// start is the time the tests begin at: the fake clock reads it, and every time the tables hold is counted from it.
var start = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

// counter is an Observer that counts what the part does.
// backlog is one report of the changes and wakes that wait.
type backlog struct {
	changes int64
	oldest  time.Duration
	wakes   int64
}

type counter struct {
	mu     sync.Mutex
	rounds map[string]int
	claims int
	// longestWait is the longest a job was ready before it was claimed.
	longestWait time.Duration
	finished    map[Outcome]int
	late        []string
	errs        []string
	errTexts    []string
	// leakedNow is the last count of leaked runs told for each kind, and leakedMax the largest of any.
	leakedNow map[string]int
	leakedMax int
	// view is the last counts told, and views how many times.
	view  View
	views int
	// backlogs is every backlog told.
	backlogs []backlog
	// target and done: done is closed when target jobs have succeeded.
	target int
	done   chan struct{}
}

// rounds is how many times the round of the name was told.
func (c *counter) roundCount(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rounds[name]
}

// errorCount is how many failures were told.
func (c *counter) errorCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.errs)
}

func newCounter() *counter {
	return &counter{rounds: map[string]int{}, finished: map[Outcome]int{}, leakedNow: map[string]int{}}
}

func (c *counter) Round(name string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.rounds[name]++
}

func (c *counter) Claimed(_ string, waited time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.claims++
	c.longestWait = max(c.longestWait, waited)
}

func (c *counter) Finished(_ string, o Outcome, _ time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.finished[o]++
	if o == Succeeded && c.target > 0 && c.finished[o] == c.target {
		close(c.done)
	}
}

func (c *counter) Error(op string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.errs = append(c.errs, op)
	c.errTexts = append(c.errTexts, op+": "+testlib.ErrorText(err))
}

func (c *counter) Late(name string, _ time.Duration, reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.late = append(c.late, name+":"+reason)
}

func (c *counter) Backlog(changes int64, oldest time.Duration, wakes int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.backlogs = append(c.backlogs, backlog{changes: changes, oldest: oldest, wakes: wakes})
}

func (c *counter) Counts(v View) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.view = v
	c.views++
}

func (c *counter) count(o Outcome) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finished[o]
}

// world is a cell with the example module (whose notes the handlers write) migrated, a fake clock and a queue.
type world struct {
	t     *testing.T
	cell  *admin.Cell
	url   string
	clock *clock.Fake
	reg   *Registry
	obs   *counter
	size  wall.Pool
	q     *Queue
	keys  *crypt.Service
	units *work.Checker
}

// newWorld makes a world. register adds what the server can run, tune changes the configuration; the queue is made after both.
func newWorld(t *testing.T, register func(w *world), tune func(c *Config)) *world {
	t.Helper()
	return newWorldIn(t, wall.Pool{}, register, tune)
}

// newWorldIn is newWorld on a pool of the size given; Config.Pool says the same size to the queue.
func newWorldIn(t *testing.T, size wall.Pool, register func(w *world), tune func(c *Config)) *world {
	t.Helper()
	w := &world{t: t, clock: clock.NewFake(start), reg: NewRegistry(), obs: newCounter(), size: size, keys: crypttest.New(t)}
	size.Participants = []tenancy.Participant{w.keys.Participant()}
	w.cell, w.url = wall.NewCellWith(t, size, wall.SourceOf(example.Name, example.Migrations()))
	// The start-up check works in Go between the statements of its transaction, which a loaded machine may stall: an idle limit a
	// test cuts short is for the queue's transactions, so the check reads the same database through a cell on the default limit.
	checked := w.cell
	if size.IdleInTx != 0 {
		checked, _ = wall.NewCellWith(t, wall.Pool{Database: w.url, Participants: size.Participants}, wall.SourceOf(example.Name, example.Migrations()))
	}
	// The jobs server's own tests write notes and record nothing: the notes are bookkeeping here, and every run is still checked.
	w.units = wall.Checker(t, checked, work.Bookkeeping{Table: "example.notes", Reason: "the notes the jobs server's tests write"})
	if register != nil {
		register(w)
	}
	cfg := Config{Cell: w.cell, Registry: w.reg, Crypt: w.keys, Recorder: recordtest.Memory(), Units: w.units, Clock: w.clock, StateClock: w.clock, Observer: w.obs, Server: "test-server", Pool: int(size.MaxConns),
		Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond}
	if tune != nil {
		tune(&cfg)
	}
	q, err := NewQueue(cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.q = q
	return w
}

// another makes a second queue on the same cell and registry, as a second server.
func (w *world) another(name string, tune func(c *Config)) *Queue {
	w.t.Helper()
	cfg := Config{Cell: w.cell, Registry: w.reg, Crypt: w.keys, Recorder: recordtest.Memory(), Units: w.units, Clock: w.clock, StateClock: w.clock, Observer: w.obs, Server: name, Pool: int(w.size.MaxConns), Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond}
	if tune != nil {
		tune(&cfg)
	}
	q, err := NewQueue(cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return q
}

// ensureKeys gives an Organization made by a bulk fixture its keys, once: a job's payload is sealed, so every Organization that
// enqueues needs them. It must be called outside a transaction.
func (w *world) ensureKeys(ctx context.Context, scope tenancy.Scope) error {
	if w.keys.IsWarm(scope.Organization().ID()) {
		return nil
	}
	return w.keys.Provision(ctx, scope)
}

// org makes an Organization and returns its scope.
func (w *world) org(slug string) tenancy.Scope {
	w.t.Helper()
	o, err := w.cell.Create(w.t.Context(), admin.CreateParams{Slug: slug})
	if err != nil {
		w.t.Fatal(err)
	}
	scope := admin.OrgScope(o)
	crypttest.Provision(w.t, w.keys, scope)
	return scope
}

// enqueue adds a job in a transaction of its own and returns its id.
func (w *world) enqueue(scope tenancy.Scope, kind string, payload any, opts ...Option) JobID {
	w.t.Helper()
	var id JobID
	err := tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		id, err = w.q.Enqueue(ctx, tx, scope, kind, payload, opts...)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.wakeUp(scope)
	return id
}

// wakeUp applies the wakes of the Organization, as a server would a moment after the request committed.
func (w *world) wakeUp(scope tenancy.Scope) {
	w.t.Helper()
	if err := w.q.applyWakes(w.t.Context(), []uuid.UUID{scope.Organization().ID()}); err != nil {
		w.t.Fatal(err)
	}
}

// step takes one visit to the round and runs what it claims, in this goroutine; it says how many jobs it ran.
func (w *world) step(q *Queue) int {
	w.t.Helper()
	ctx := w.t.Context()
	orgs, err := takeTurnsApplied(ctx, q)
	if err != nil {
		w.t.Fatal(err)
	}
	ran := 0
	for _, org := range orgs {
		c, err := q.visit(ctx, org)
		if err != nil {
			w.t.Fatal(err)
		}
		if c != nil {
			q.execute(ctx, ctx, c)
			ran++
		}
	}
	return ran
}

// drain steps until a step runs nothing, and says how many jobs ran.
func (w *world) drain(q *Queue) int {
	w.t.Helper()
	total := 0
	for {
		n := w.step(q)
		if n == 0 {
			return total
		}
		total += n
	}
}

// notes lists the notes of an Organization, all of them.
func notes(t *testing.T, scope tenancy.Scope) []example.Note {
	t.Helper()
	var out []example.Note
	for after := uuid.Nil; ; {
		var page []notesdb.ExampleNote
		err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			page, err = notesdb.New(tx).ListNotes(ctx, notesdb.ListNotesParams{OrgID: scope.Organization().ID(), AfterID: after, PageSize: 1000})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page {
			out = append(out, example.Note{ID: r.ID, Body: r.Body, CreatedAt: r.CreatedAt})
		}
		if len(page) < 1000 {
			return out
		}
		after = page[len(page)-1].ID
	}
}

// addNote is a handler's effect: one note, whose text says which job wrote it.
func addNote(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, body string) error {
	_, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: scope.Organization().ID(), ID: uuid.New(), Body: body})
	return err
}

// noteHandler writes one note with the payload's text and counts the runs.
func noteHandler(runs *atomic.Int64) txHandler {
	return func(ctx context.Context, tx tenancy.Tx, lease Lease, payload []byte) error {
		runs.Add(1)
		return addNote(ctx, tx, lease.Scope, string(payload))
	}
}

// hasWork asks the round whether any Organization is ready.
func hasWork(ctx context.Context, q *Queue, tx tenancy.Tx) (bool, error) {
	return claimdb.New(tx).HasWork(ctx, q.now())
}

// testGlobal runs fn in cell-wide work of the test's choosing.
func testGlobal(t *testing.T, w *world, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	t.Helper()
	return admin.Global(t.Context(), w.cell, "jobs.test", fn)
}

// jobOrgRows counts the Organizations in the round.
func jobOrgRows(t *testing.T, w *world) int {
	t.Helper()
	return jobOrgRowsAt(t.Context(), t, w)
}

// jobOrgRowsAt is jobOrgRows for code that has a context of its own to pass.
func jobOrgRowsAt(ctx context.Context, t *testing.T, w *world) int {
	t.Helper()
	var n int64
	err := admin.ReadGlobal(ctx, w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = claimdb.New(tx).CountRound(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// errors counts the errors the observer was told of for an operation.
func (c *counter) errors(op string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, e := range c.errs {
		if e == op {
			n++
		}
	}
	return n
}

func (c *counter) Leaked(kind string, running int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.leakedNow[kind] = running
	c.leakedMax = max(c.leakedMax, running)
}

// leaked is the last count of leaked runs told for the kind.
func (c *counter) leaked(kind string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.leakedNow[kind]
}

// await looks again and again until the condition holds, ending only at a long safety limit, as a failure: no outcome depends on
// a pause being long enough.
func await(ctx context.Context, t *testing.T, what string, holds func(context.Context) bool) {
	t.Helper()
	for range 6000 {
		if holds(ctx) {
			return
		}
		if err := wait.For(ctx, what, 5*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("%s did not happen within thirty seconds", what)
}

// takeTurnsApplied is the next batch of the round once the wakes that wait have been applied, as a worker would have them.
func takeTurnsApplied(ctx context.Context, q *Queue) ([]uuid.UUID, error) {
	if _, err := q.sweepWakes(ctx); err != nil {
		return nil, err
	}
	return q.takeTurns(ctx)
}

// texts are the messages of the errors told for the operation.
func (c *counter) texts(op string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, e := range c.errTexts {
		if strings.HasPrefix(e, op+": ") {
			out = append(out, e)
		}
	}
	return out
}
