package data_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// holdWorld is a module "notes" with notes and the edge "next" between them, one Organization and units of work for the module. The
// statements of these tests are raw SQL, which only this package may hold.
type holdWorld struct {
	t     *testing.T
	url   string
	scope tenancy.Scope
	notes *graph.Units
	units worktest.Units
}

func newHoldWorld(t *testing.T) *holdWorld {
	t.Helper()
	cell, url := wall.NewCellWith(t, wall.Pool{})
	scope := wall.NewOrganization(t, cell, "acme")
	reg := graph.NewRegistry()
	err := reg.Declare("notes", graph.Decl{
		Nodes: []graph.NodeKind{{Name: "notes.note", Explain: "A note."}},
		Edges: []graph.EdgeKind{{Name: "notes.next", Explain: "A note comes before another.", From: []string{"notes.note"}, To: []string{"notes.note"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.Seal(); err != nil {
		t.Fatal(err)
	}
	g, err := graph.New(reg, graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	kinds := entry.NewRegistry()
	if err = kinds.Declare("notes", entry.Spec{Kind: "notes.changed", Explain: "The notes changed."}); err != nil {
		t.Fatal(err)
	}
	door := recordtest.Memory()
	rec, err := records.New(t.Context(), kinds, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return door.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	return &holdWorld{t: t, url: url, scope: scope, notes: g.UnitsFor("notes", nil, nil), units: worktest.Units{Module: "notes", Recorder: rec, Checker: wall.Checker(t, cell)}}
}

func note(key string) graph.Ref { return graph.Ref{Kind: "notes.note", Key: key} }

// do runs a unit of the module that records its entry after fn.
func (w *holdWorld) do(fn func(ctx context.Context, u *work.Unit) error) error {
	return w.units.Do(w.t.Context(), w.scope, false, func(ctx context.Context, u *work.Unit) error {
		if err := fn(ctx, u); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.note", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
}

func (w *holdWorld) seed(keys ...string) {
	w.t.Helper()
	b := graph.Batch{}
	for _, k := range keys {
		b.Nodes = append(b.Nodes, graph.Node{Ref: note(k), How: graph.Observed})
	}
	if err := w.do(func(ctx context.Context, u *work.Unit) error { _, err := w.notes.WriteIn(ctx, u, b); return err }); err != nil {
		w.t.Fatal(err)
	}
	e := graph.Batch{}
	for i := 1; i < len(keys); i++ {
		e.Edges = append(e.Edges, graph.Edge{Kind: "notes.next", From: note(keys[i-1]), To: note(keys[i]), How: graph.Observed})
	}
	if err := w.do(func(ctx context.Context, u *work.Unit) error { _, err := w.notes.WriteIn(ctx, u, e); return err }); err != nil {
		w.t.Fatal(err)
	}
}

const planSetting = "SELECT current_setting('enable_seqscan') || '/' || current_setting('statement_timeout')"

// A read of the graph in a unit holds the planner to indexes for the read only. After each form of read, on success and on an error,
// the module's own statements in the same unit run with the settings they had before: a statement that takes longer than the
// hold's statement timeout still finishes.
func TestAGraphReadInAUnitLeavesTheUnitsOwnStatementsUnheld(t *testing.T) {
	w := newHoldWorld(t)
	w.seed("a", "b")
	err := w.do(func(ctx context.Context, u *work.Unit) error {
		var before string
		if err := u.Tx().QueryRow(ctx, planSetting).Scan(&before); err != nil {
			return err
		}
		after := func(what string) {
			var got string
			if err := u.Tx().QueryRow(ctx, planSetting).Scan(&got); err != nil {
				t.Fatalf("after %s: %v", what, err)
			}
			if got != before || before == "off/2s" {
				t.Errorf("after %s the unit's own statements run with %s, before the read %s", what, got, before)
			}
			if _, err := u.Tx().Exec(ctx, "SELECT pg_sleep(2.3)"); err != nil {
				t.Errorf("after %s a statement of 2.3 s: %v", what, err)
			}
		}
		q := graph.NeighborQuery{Of: note("a"), Kind: "notes.next", Direction: graph.Out}
		if _, err := w.notes.NodeIn(ctx, u, note("a"), nil); err != nil {
			t.Error(err)
		}
		after("a node read")
		if _, err := w.notes.NeighborsIn(ctx, u, q); err != nil {
			t.Error(err)
		}
		after("a neighbors read")
		if _, err := w.notes.WalkIn(ctx, u, graph.WalkQuery{From: note("a"), Kinds: []string{"notes.next"}, Direction: graph.Out}); err != nil {
			t.Error(err)
		}
		after("a walk")
		q.After = "not-a-cursor"
		if _, err := w.notes.NeighborsIn(ctx, u, q); !errors.Is(err, graph.ErrBadCursor) {
			t.Errorf("a forged cursor: %v", err)
		}
		after("a read that failed")
		if _, err := w.notes.NodeIn(ctx, u, note("zzz"), nil); !errors.Is(err, graph.ErrNotFound) {
			t.Errorf("a missing node: %v", err)
		}
		after("a read that found nothing")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A walk that runs out of time inside a unit says so and leaves the unit alive: the statement the database ended is rolled back
// with the read's savepoint, and the unit's own writes before it commit. The walk is held up by a lock another connection holds on
// the edges, so its first statement is ended by the statement timeout.
func TestAWalkThatRunsOutOfTimeLeavesTheUnitAliveAndItsWritesKept(t *testing.T) {
	w := newHoldWorld(t)
	w.seed("a", "b", "c")
	owner := testlib.OwnerAccessTo(t.Context(), t, w.url)
	var cut graph.Cut
	err := w.do(func(ctx context.Context, u *work.Unit) error {
		if _, err := w.notes.WriteIn(ctx, u, graph.Batch{Nodes: []graph.Node{{Ref: note("d"), How: graph.Observed}}}); err != nil {
			return err
		}
		return owner.Try(ctx, func(ctx context.Context, tx data.DBTX) error {
			if _, err := tx.Exec(ctx, "LOCK TABLE kernel.graph_edges IN ACCESS EXCLUSIVE MODE"); err != nil {
				return err
			}
			walk, err := w.notes.WalkIn(ctx, u, graph.WalkQuery{From: note("a"), Kinds: []string{"notes.next"}, Direction: graph.Out, Budget: graph.Budget{Depth: 3, Time: 80 * time.Millisecond}})
			cut = walk.Cut
			return err
		})
	})
	if err != nil {
		t.Fatalf("the unit after a walk that ran out of time: %v", err)
	}
	if cut != graph.CutTime {
		t.Errorf("the walk was cut by %q, want time", cut)
	}
	err = w.do(func(ctx context.Context, u *work.Unit) error {
		_, found := w.notes.NodeIn(ctx, u, note("d"), nil)
		return found
	})
	if err != nil {
		t.Errorf("the write made before the walk: %v", err)
	}
}

// A brief hold gives the transaction its planner settings back, and a statement the hold's timeout ended does not abort it.
func TestABriefHoldIsUndoneAndSurvivesAStatementItEnded(t *testing.T) {
	pool := openPool(t, data.Config{})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		var before string
		if err := tx.QueryRow(ctx, planSetting).Scan(&before); err != nil {
			return err
		}
		_, end, err := data.HoldToIndexesBriefly(ctx, tx, 50*time.Millisecond)
		if err != nil {
			return err
		}
		var held string
		if err = tx.QueryRow(ctx, planSetting).Scan(&held); err != nil || held != "off/50ms" {
			t.Errorf("held: %s, %v", held, err)
		}
		_, sleepErr := tx.Exec(ctx, "SELECT pg_sleep(1)")
		if !data.StatementTimedOut(sleepErr) {
			t.Errorf("a statement past the timeout: %v", sleepErr)
		}
		if err = end(ctx); err != nil {
			t.Errorf("the end of the hold after a statement it ended: %v", err)
		}
		var after string
		if err = tx.QueryRow(ctx, planSetting).Scan(&after); err != nil || after != before {
			t.Errorf("after the hold: %s, %v, want %s", after, err, before)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A transaction lent to a call is bounded and closed: a statement that runs past the timeout is an error of the call and leaves the
// transaction usable, the transaction's own statement timeout is put back when the call is done, and a handle kept past the call is
// refused.
func TestATransactionLentForOneCallIsBoundedAndClosedAfterIt(t *testing.T) {
	w := newHoldWorld(t)
	err := w.do(func(ctx context.Context, u *work.Unit) error {
		var before, during, after string
		if err := u.Tx().QueryRow(ctx, "SELECT current_setting('statement_timeout')").Scan(&before); err != nil {
			return err
		}
		var kept data.DBTX
		if err := data.Lend(ctx, u.Tx(), 300*time.Millisecond, func(ctx context.Context, lent data.DBTX) error {
			kept = lent
			return lent.QueryRow(ctx, "SELECT current_setting('statement_timeout')").Scan(&during)
		}); err != nil {
			t.Errorf("a call that answered: %v", err)
		}
		if err := u.Tx().QueryRow(ctx, "SELECT current_setting('statement_timeout')").Scan(&after); err != nil || after != before || during != "300ms" {
			t.Errorf("the statement timeout was %s before, %s during the call and %s after (%v)", before, during, after, err)
		}
		if _, err := kept.Exec(ctx, "SELECT 1"); !errors.Is(err, data.ErrLentClosed) {
			t.Errorf("a handle kept past the call: %v", err)
		}
		err := data.Lend(ctx, u.Tx(), 100*time.Millisecond, func(ctx context.Context, lent data.DBTX) error {
			_, serr := lent.Exec(ctx, "SELECT pg_sleep(2)")
			return serr
		})
		if !data.StatementTimedOut(err) {
			t.Errorf("a statement past the timeout: %v", err)
		}
		if _, err = u.Tx().Exec(ctx, "SELECT 1"); err != nil {
			t.Errorf("the transaction after a call that timed out: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// stalling is a transaction whose clean-up statements (the rollback and the release of a savepoint) stall until their context ends,
// as a connection that does not answer would: it records whether the context of the statement had a deadline.
type stalling struct {
	data.DBTX
	deadlines chan bool
}

func (s stalling) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.HasPrefix(sql, "ROLLBACK TO SAVEPOINT") {
		_, has := ctx.Deadline()
		s.deadlines <- has
		select {
		case <-ctx.Done():
			return pgconn.CommandTag{}, ctx.Err()
		case <-time.After(30 * time.Second):
			return pgconn.CommandTag{}, errors.New("the rollback stalled for good: it had no deadline")
		}
	}
	return s.DBTX.Exec(ctx, sql, args...)
}

// The rollback of a lent call that failed runs detached from the caller's context (a caller that gave up still gets its savepoint
// undone) and is bounded: a rollback that stalls ends at the grace with a deadline error instead of holding the transaction.
func TestTheRollbackOfALentCallIsDetachedAndBounded(t *testing.T) {
	w := newHoldWorld(t)
	err := w.do(func(ctx context.Context, u *work.Unit) error {
		caller, giveUp := context.WithCancel(ctx)
		s := stalling{DBTX: u.Tx(), deadlines: make(chan bool, 1)}
		start := time.Now()
		err := data.LendWithGrace(caller, s, time.Second, 200*time.Millisecond, func(context.Context, data.DBTX) error {
			giveUp() // the caller gives up while the call runs
			return errors.New("the hook failed")
		})
		if has := <-s.deadlines; !has {
			t.Error("the rollback ran without a deadline")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a rollback that stalled: %v", err)
		}
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("the stalled rollback held the call for %v", took)
		}
		return errors.New("end the unit")
	})
	if err == nil {
		t.Fatal("the unit committed")
	}
}

// The release of a read's hold is bounded the same way, whatever context the caller hands it.
func TestTheReleaseOfAReadsHoldIsBounded(t *testing.T) {
	w := newHoldWorld(t)
	_ = w.do(func(ctx context.Context, u *work.Unit) error {
		s := stalling{DBTX: u.Tx(), deadlines: make(chan bool, 2)}
		_, release, err := data.HoldToIndexesBriefly(ctx, s, 0)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- release(context.Background()) }()
		select {
		case err = <-done:
			if !errors.Is(err, context.DeadlineExceeded) || !<-s.deadlines {
				t.Errorf("a release that stalled: %v", err)
			}
		case <-time.After(data.DetachGrace + 5*time.Second):
			t.Error("the release of the hold was not bounded")
		}
		return errors.New("end the unit")
	})
}
