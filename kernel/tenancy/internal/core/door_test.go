package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// world is a cell with two Organizations and a table that is behind the wall (the test fixture's widgets).
type world struct {
	cell *Cell
	url  string
	a, b Organization
}

func newWorld(t *testing.T) *world { return newWorldConns(t, 0) }

// newWorldConns is newWorld on a pool of at most conns connections (the default when zero).
func newWorldConns(t *testing.T, conns int32) *world {
	t.Helper()
	url := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: url, LockTimeout: 400 * time.Millisecond, MaxConns: conns})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellOn(t, pool, "c1")
	return &world{cell: cell, url: url, a: mustCreate(t, cell, "alpha"), b: mustCreate(t, cell, "bravo")}
}

func widget(t *testing.T, o Organization, name string) uuid.UUID {
	t.Helper()
	id := newID(t)
	err := InOrg(t.Context(), OrgScope(o), Options{}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: o.ID(), ID: id, Name: name})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func visible(t *testing.T, o Organization, opts Options) int64 {
	t.Helper()
	var n int64
	err := InOrg(t.Context(), OrgScope(o), opts, func(ctx context.Context, tx Tx) (err error) {
		n, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestTheDoorShowsAnOrganizationOnlyItsOwnRows(t *testing.T) {
	w := newWorld(t)
	widget(t, w.a, "a-one")
	widget(t, w.a, "a-two")
	idB := widget(t, w.b, "b-one")
	if got := visible(t, w.a, Options{}); got != 2 {
		t.Errorf("A sees %d rows, want its 2", got)
	}
	if got := visible(t, w.b, Options{ReadOnly: true}); got != 1 {
		t.Errorf("B sees %d rows, want its 1", got)
	}
	// A asks for B's row by its id, naming B as the owner: the wall answers as if it were not there.
	read := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.b.ID(), ID: idB})
		return err
	})
	if !data.IsNoRows(read) {
		t.Errorf("A read B's row: %v", read)
	}
	// And the reverse change: A cannot rename B's row either, though it names it exactly.
	rename := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: w.b.ID(), ID: idB, Name: "taken"})
		return err
	})
	if !data.IsNoRows(rename) {
		t.Errorf("A renamed B's row: %v", rename)
	}
}

func TestTheDatabaseRefusesARowWithTheWrongOrganizationAndAMoveToAnother(t *testing.T) {
	w := newWorld(t)
	own := widget(t, w.a, "movable")
	insertWrong := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.b.ID(), ID: newID(t), Name: "planted"})
		return err
	})
	if kind, _, ok := data.Violation(insertWrong); !ok || kind != data.PolicyViolation {
		t.Errorf("an insert for B inside A: %v", insertWrong)
	}
	move := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).MoveWidget(ctx, fixturedb.MoveWidgetParams{ToOrg: w.b.ID(), OrgID: w.a.ID(), ID: own})
		return err
	})
	if kind, _, ok := data.Violation(move); !ok || kind != data.PolicyViolation {
		t.Errorf("a move of A's row to B: %v", move)
	}
	if got := visible(t, w.b, Options{ReadOnly: true}); got != 0 {
		t.Errorf("B holds %d rows after the refused insert and move", got)
	}
}

func TestACheckBeforeCommitCatchesATransactionThatRebindsItself(t *testing.T) {
	w := newWorld(t)
	for name, to := range map[string]string{"another Organization": w.b.ID().String(), "no Organization": ""} {
		err := InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, tx Tx) error {
			q := fixturedb.New(tx)
			if _, err := q.CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: "doomed"}); err != nil {
				return err
			}
			return q.SetOrg(ctx, to)
		})
		if !errors.Is(err, ErrWrongOrganization) || !errors.Is(err, data.ErrCheckFailed) {
			t.Errorf("rebound to %s: got %v", name, err)
		}
	}
	if got := visible(t, w.a, Options{ReadOnly: true}); got != 0 {
		t.Errorf("A kept %d rows of a transaction that was rolled back", got)
	}
}

func TestAConnectionThatCarriesABindingIsRefusedAndClosed(t *testing.T) {
	url := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: url, MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellOn(t, pool, "c1")
	o := mustCreate(t, cell, "stale")
	// The one connection is left bound outside a transaction, as a hostile statement might leave it.
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return fixturedb.New(tx).LeakOrg(ctx, o.ID().String())
	})
	if err != nil {
		t.Fatal(err)
	}
	err = InOrg(t.Context(), OrgScope(o), Options{ReadOnly: true}, func(context.Context, Tx) error { return nil })
	if !errors.Is(err, data.ErrStaleBinding) {
		t.Fatalf("got %v, want a stale binding", err)
	}
	// The connection was closed, so the next transaction starts clean.
	if err = InOrg(t.Context(), OrgScope(o), Options{ReadOnly: true}, func(context.Context, Tx) error { return nil }); err != nil {
		t.Fatalf("after the refusal: %v", err)
	}
}

func TestASuspendedOrganizationCanBeReadAndNotWritten(t *testing.T) {
	w := newWorld(t)
	widget(t, w.a, "kept")
	if _, err := w.cell.Suspend(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if got := visible(t, w.a, Options{ReadOnly: true}); got != 1 {
		t.Errorf("a suspended Organization reads %d rows, want 1", got)
	}
	err := InOrg(t.Context(), OrgScope(w.a), Options{}, func(context.Context, Tx) error { return nil })
	if !errors.Is(err, ErrSuspended) {
		t.Errorf("a write transaction on a suspended Organization: %v", err)
	}
	if _, err = w.cell.Resume(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	widget(t, w.a, "after-resume")
}

func TestADeletingOrganizationRefusesWritesAndReads(t *testing.T) {
	w := newWorld(t)
	widget(t, w.a, "doomed")
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	for _, opts := range []Options{{}, {ReadOnly: true}} {
		err := InOrg(t.Context(), OrgScope(w.a), opts, func(context.Context, Tx) error { return errors.New("fn must not run") })
		if !errors.Is(err, ErrGone) {
			t.Errorf("options %+v on a deleting Organization: %v", opts, err)
		}
	}
	if _, err := w.cell.finishDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(context.Context, Tx) error { return nil }); !errors.Is(err, ErrGone) {
		t.Errorf("a deleted Organization: %v", err)
	}
}

func TestTheDoorRefusesAScopeMadeFromNothingAndAnOrganizationItDoesNotKnow(t *testing.T) {
	w := newWorld(t)
	noop := func(context.Context, Tx) error { return errors.New("fn must not run") }
	if err := InOrg(t.Context(), Scope{}, Options{}, noop); !errors.Is(err, ErrNoScope) {
		t.Errorf("a zero scope: %v", err)
	}
	ghost := Organization{cell: w.cell, id: newID(t), slug: "ghost", state: Active}
	if err := InOrg(t.Context(), OrgScope(ghost), Options{}, noop); !errors.Is(err, ErrNotFound) {
		t.Errorf("an Organization that does not exist: %v", err)
	}
	other := cellOn(t, w.cell.pool, "c2")
	foreign := Organization{cell: other, id: w.a.ID(), slug: "alpha", state: Active}
	var here *NotHereError
	if err := InOrg(t.Context(), OrgScope(foreign), Options{}, noop); !errors.As(err, &here) || here.HomeCell != "c1" {
		t.Errorf("an Organization of another cell: %v", err)
	}
}

func TestAReadOnlyTransactionRefusesAWrite(t *testing.T) {
	w := newWorld(t)
	err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: "nope"})
		return err
	})
	if !errors.Is(err, data.ErrReadOnly) {
		t.Errorf("got %v, want a read-only refusal", err)
	}
}

func TestReadOnlyWorkRunsOnTheReadLoginWhenTheCellHasOne(t *testing.T) {
	w := newWorld(t)
	read, err := data.Open(t.Context(), data.Config{URL: testlib.ReadURL(t, w.url), Name: "launchway-test-read"})
	if err != nil {
		t.Fatalf("the data layer does not open a pool as the read login: %v", err)
	}
	t.Cleanup(read.Close)
	cell, err := New(Config{Name: "c1", Pool: w.cell.pool, ReadPool: read, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	o, err := cell.GetByID(t.Context(), w.a.ID())
	if err != nil {
		t.Fatal(err)
	}
	login := func(opts Options) (who string) {
		if lerr := InOrg(t.Context(), OrgScope(o), opts, func(ctx context.Context, tx Tx) (err error) {
			who, err = fixturedb.New(tx).LoginName(ctx)
			return err
		}); lerr != nil {
			t.Fatal(lerr)
		}
		return who
	}
	if got := login(Options{ReadOnly: true}); got != testlib.ReadLogin {
		t.Errorf("read-only work ran as %s", got)
	}
	if got := login(Options{}); got != testlib.AppLogin {
		t.Errorf("read-write work ran as %s", got)
	}
	// The read login sees through the same wall: its own Organization's rows and no others.
	widget(t, w.a, "seen-by-reader")
	widget(t, w.b, "not-seen")
	var n int64
	err = InOrg(t.Context(), OrgScope(o), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
		n, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	if err != nil || n != 1 {
		t.Errorf("the read login sees %d rows, %v", n, err)
	}
}

func TestAWriterBlocksASuspensionUntilItCommitsAndAReaderDoesNot(t *testing.T) {
	w := newWorld(t)
	var duringWrite, duringRead error
	base := t.Context()
	err := InOrg(t.Context(), OrgScope(w.a), Options{}, func(context.Context, Tx) error {
		_, duringWrite = w.cell.Suspend(base, w.a.ID())
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(duringWrite, data.ErrLockTimeout) {
		t.Errorf("a suspension while a write is running: %v", duringWrite)
	}
	err = InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(context.Context, Tx) error {
		_, duringRead = w.cell.Suspend(base, w.a.ID())
		return nil
	})
	if err != nil || duringRead != nil {
		t.Errorf("a suspension while a read is running: %v, %v", err, duringRead)
	}
}

func TestTheContextOfTheFunctionCarriesTheOrganizationIDForLogsOnly(t *testing.T) {
	w := newWorld(t)
	if _, ok := OrganizationIDFromContext(t.Context()); ok {
		t.Fatal("a fresh context names an Organization")
	}
	var seen uuid.UUID
	err := InOrg(t.Context(), OrgScope(w.a), Options{ReadOnly: true}, func(ctx context.Context, _ Tx) error {
		seen, _ = OrganizationIDFromContext(ctx)
		return nil
	})
	if err != nil || seen != w.a.ID() {
		t.Fatalf("saw %v, %v", seen, err)
	}
	if got, ok := OrganizationIDFromContext(WithScope(t.Context(), OrgScope(w.b))); !ok || got != w.b.ID() {
		t.Errorf("WithScope: %v, %v", got, ok)
	}
}

func TestAGlobalTransactionSeesNoRowOfAWalledTable(t *testing.T) {
	w := newWorld(t)
	widget(t, w.a, "walled-a")
	widget(t, w.b, "walled-b")
	var n int64
	err := Global(t.Context(), w.cell, "test.look", func(ctx context.Context, tx data.DBTX) (err error) {
		n, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	if err != nil || n != 0 {
		t.Fatalf("global work sees %d rows of a walled table, %v", n, err)
	}
	write := Global(t.Context(), w.cell, "test.write", func(ctx context.Context, tx data.DBTX) error {
		_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: "sneaked"})
		return err
	})
	if kind, _, ok := data.Violation(write); !ok || kind != data.PolicyViolation {
		t.Errorf("global work wrote a walled table: %v", write)
	}
	if got := visible(t, w.a, Options{ReadOnly: true}); got != 1 {
		t.Errorf("A holds %d rows, want its 1", got)
	}
}
