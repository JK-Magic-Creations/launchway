package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func needPG(t *testing.T) {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("advisory locks are PostgreSQL's")
	}
}

// hold takes a session lock on a connection of its own and gives it back at the end of the test.
func (e *Engine) holdForTest(t *testing.T, q string, args ...any) {
	t.Helper()
	conn, err := e.db.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock_all()`)
		_ = conn.Close()
	})
}

func shortWait(t *testing.T) {
	old := store.LockWait
	store.LockWait = 400 * time.Millisecond
	t.Cleanup(func() { store.LockWait = old })
}

func createSource(e *Engine, project string) error {
	_, err := e.CreateEventSource(context.Background(), EventSource{Project: project, Name: "one", Ref: "main"}, "x", testSealer{})
	return err
}

// A name a tenant chooses can hash to any number, and so to a fixed lock's: it must not wait behind that lock.
func TestAKeyThatHashesToAFixedLockDoesNotWaitBehindIt(t *testing.T) {
	needPG(t)
	shortWait(t)
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	var h int64
	if err := e.db.QueryRow(`SELECT hashtext('event_sources:app')`).Scan(&h); err != nil {
		t.Fatal(err)
	}
	e.holdForTest(t, `SELECT pg_advisory_lock($1)`, h) // the one-number form: where the fixed locks are
	done := make(chan error, 1)
	go func() { done <- createSource(e, "app") }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the limited call waits behind a lock of the one-number form")
	}
}

// A lock that is held (another request in the middle of the same limit) is a conflict the client may try again, in time.
func TestAHeldLimitLockIsAConflictNotAHang(t *testing.T) {
	needPG(t)
	shortWait(t)
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	e.holdForTest(t, `SELECT pg_advisory_lock($1, hashtext('event_sources:app'))`, store.LockClassKeyed)
	start := time.Now()
	err := createSource(e, "app")
	if !errors.Is(err, ErrConflict) || time.Since(start) > 5*time.Second {
		t.Fatalf("after %v: %v", time.Since(start), err)
	}
	e.holdForTest(t, `SELECT pg_advisory_lock($1, hashtext('inspect:actor:ada'))`, store.LockClassKeyed)
	_, err = e.EnqueueInspect(InspectRequest{Target: inspectTarget(), Kind: InspectExec, Actor: "ada", SessionLimit: 1})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("an inspection: %v", err)
	}
}

// The audit chain's lock and the scaling leader's are different locks: a leader that holds its lock for as long as it leads
// must not hold up the audit.
func TestAuditIsNotBlockedWhileAScalingLeaderLeads(t *testing.T) {
	needPG(t)
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	ld := e.ScalingLeader()
	defer ld.Release()
	if !ld.Lead(context.Background()) {
		t.Fatal("no leader on an empty database")
	}
	done := make(chan error, 1)
	go func() { done <- e.appendAudit(AuditEntry{At: 1, User: "ada", Action: "test.append"}) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the audit append waits behind the scaling leader")
	}
}

// A server of the old build leads by the old number: a new one does not lead beside it.
func TestANewServerDoesNotLeadBesideAnOldOne(t *testing.T) {
	needPG(t)
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	e.holdForTest(t, `SELECT pg_advisory_lock($1)`, store.LockScalingLegacy)
	ld := e.ScalingLeader()
	defer ld.Release()
	if ld.Lead(context.Background()) {
		t.Fatal("it leads while an older server holds the old number")
	}
}

// Two inputs at the same moment take the same number: the loser is told to send again, not given the database's error.
func TestConcurrentSessionInputsAreConflictsNotFailures(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	id := takenSession(t, e, "ada", 3)
	errs := make(chan error, 16)
	for i := 0; i < 16; i++ {
		go func() { errs <- e.PushSessionInput(id, "ada", "x") }()
	}
	for i := 0; i < 16; i++ {
		if err := <-errs; err != nil && !errors.Is(err, ErrConflict) {
			t.Fatalf("%v", err)
		}
	}
}
