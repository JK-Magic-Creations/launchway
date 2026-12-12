package core

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// asking is a participant whose Refuse is the function a test gives it; it erases nothing.
type asking struct {
	name   string
	refuse func(ctx context.Context, scope Scope) error
}

func (a *asking) Name() string                                  { return a.name }
func (a *asking) Refuse(ctx context.Context, scope Scope) error { return a.refuse(ctx, scope) }
func (*asking) Erase(context.Context, *Erasure) (bool, error)   { return true, nil }

func assertState(t *testing.T, w *world, o Organization, want State) {
	t.Helper()
	if got, err := w.cell.GetByID(t.Context(), o.ID()); err != nil || got.State() != want {
		t.Fatalf("the Organization is %s, %v: want %s", got.State(), err, want)
	}
}

func TestOnlyARealRefusalRefusesTheDeletion(t *testing.T) {
	broken := errors.New("the store did not answer")
	var answer error
	w := worldWith(t, &asking{name: "blob", refuse: func(context.Context, Scope) error { return answer }})
	for name, c := range map[string]struct {
		err     error
		refused bool
	}{
		"a failure":           {broken, false},
		"a cancelled context": {context.Canceled, false},
		"a refusal":           {Refused(errHeld), true},
		"a bare refusal":      {Refused(nil), true},
	} {
		answer = c.err
		_, err := w.cell.BeginDeletion(t.Context(), w.a.ID())
		if errors.Is(err, ErrDeletionRefused) != c.refused {
			t.Errorf("%s: %v, refused %v, want %v", name, err, errors.Is(err, ErrDeletionRefused), c.refused)
		}
		if !c.refused && !errors.Is(err, c.err) {
			t.Errorf("%s: %v, want the participant's failure", name, err)
		}
		assertState(t, w, w.a, Active)
	}
}

func TestRefuseReadsOnTheWriteLoginEvenWhenTheCellHasAReadLogin(t *testing.T) {
	base := newWorld(t)
	read, err := data.Open(t.Context(), data.Config{URL: testlib.ReadURL(t, base.url), Name: "launchway-test-read"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(read.Close)
	var who string
	cell := cellWith(t, base.cell.pool, read, &asking{name: "blob", refuse: func(ctx context.Context, scope Scope) error {
		return InOrg(ctx, scope, Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
			if who, err = fixturedb.New(tx).LoginName(ctx); err != nil {
				return err
			}
			// The transaction is still read-only.
			_, err = fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: scope.org.id, ID: newID(t), Name: "no"})
			return err
		})
	}})
	_, err = cell.BeginDeletion(t.Context(), base.a.ID())
	if who != testlib.AppLogin || !errors.Is(err, data.ErrReadOnly) {
		t.Fatalf("Refuse read as %s (want %s), and a write in it gave %v (want a read-only refusal)", who, testlib.AppLogin, err)
	}
	// Outside the start of a deletion read-only work still goes to the read login.
	o, err := cell.GetByID(t.Context(), base.b.ID())
	if err != nil {
		t.Fatal(err)
	}
	err = InOrg(t.Context(), OrgScope(o), Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
		who, err = fixturedb.New(tx).LoginName(ctx)
		return err
	})
	if err != nil || who != testlib.ReadLogin {
		t.Fatalf("read-only work outside the start of a deletion ran as %s, %v", who, err)
	}
}

func TestConcurrentStartsOfDeletionDoNotExhaustThePool(t *testing.T) {
	reader := &asking{name: "blob", refuse: func(ctx context.Context, scope Scope) error {
		return InOrg(ctx, scope, Options{ReadOnly: true}, func(ctx context.Context, tx Tx) error {
			_, err := fixturedb.New(tx).CountVisibleWidgets(ctx)
			return err
		})
	}}
	w := worldOn(t, data.Config{LockTimeout: 5 * time.Second, MaxConns: 2, AcquireTimeout: time.Second}, reader)
	orgs := []Organization{w.a, w.b}
	for _, slug := range []string{"charlie", "delta", "echo", "foxtrot"} {
		orgs = append(orgs, mustCreate(t, w.cell, slug))
	}
	errs := make(chan error, len(orgs))
	for _, o := range orgs {
		go func() {
			_, err := w.cell.BeginDeletion(t.Context(), o.ID())
			errs <- err
		}()
	}
	for range orgs {
		if err := <-errs; err != nil {
			t.Errorf("a start of deletion among %d at once on a pool of two: %v", len(orgs), err)
		}
	}
	for _, o := range orgs {
		assertState(t, w, o, Deleting)
	}
}

func TestAParticipantThatTakesTooLongIsCutShortBeforeTheDatabaseEndsTheStep(t *testing.T) {
	slow := &asking{name: "blob", refuse: func(ctx context.Context, _ Scope) error {
		// The participant answers only when its context ends: never, unless the start of the deletion ends it.
		<-ctx.Done()
		return ctx.Err()
	}}
	w := worldOn(t, data.Config{LockTimeout: 400 * time.Millisecond, IdleInTxTimeout: 1500 * time.Millisecond}, slow)
	_, err := w.cell.BeginDeletion(t.Context(), w.a.ID())
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, ErrDeletionRefused) || errors.Is(err, data.ErrIdleInTransaction) {
		t.Fatalf("a participant that did not answer in time: %v", err)
	}
	assertState(t, w, w.a, Active)
	widget(t, w.a, "after-the-timeout")
}

func TestAConcurrentWriterCommitsBeforeRefuseLooks(t *testing.T) {
	var saw int64
	seer := &asking{name: "blob", refuse: func(ctx context.Context, scope Scope) error {
		return InOrg(ctx, scope, Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
			saw, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
			return err
		})
	}}
	w := worldOn(t, data.Config{LockTimeout: 10 * time.Second}, seer)
	watch := testlib.Watch(t, w.url)
	holding, release, written := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		written <- InOrg(t.Context(), OrgScope(w.a), Options{}, func(ctx context.Context, tx Tx) error {
			_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: "in-flight"})
			close(holding)
			<-release
			return err
		})
	}()
	<-holding
	began := make(chan error, 1)
	go func() {
		_, err := w.cell.BeginDeletion(t.Context(), w.a.ID())
		began <- err
	}()
	// The start of the deletion waits for the writer's lock: the database says a session waits.
	for !watch.LockWaiting(t.Context()) {
		if err := t.Context().Err(); err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	if err := <-began; err != nil {
		t.Fatal(err)
	}
	if saw != 1 {
		t.Fatalf("Refuse saw %d rows, want the one the writer committed while the deletion waited", saw)
	}
}

func TestAParticipantThatPanicsLeavesTheOrganizationAsItWas(t *testing.T) {
	panics := true
	w := worldWith(t, &asking{name: "blob", refuse: func(context.Context, Scope) error {
		if panics {
			panic("the participant broke")
		}
		return nil
	}})
	task := spawn.Go(t.Context(), "begin-deletion", func(ctx context.Context) error {
		_, err := w.cell.BeginDeletion(ctx, w.a.ID())
		return err
	})
	var broke *spawn.PanicError
	if err := task.Wait(t.Context()); !errors.As(err, &broke) || broke.Value != "the participant broke" {
		t.Fatalf("the start of the deletion: %v, want the participant's panic to go on", err)
	}
	assertState(t, w, w.a, Active)
	// Neither the Organization's lock nor the cell's one start of deletion is held.
	widget(t, w.a, "after-the-panic")
	panics = false
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
}

// recorded is the participants of a deletion the Organization's row holds.
func recorded(t *testing.T, w *world, o Organization) []string {
	t.Helper()
	var names []string
	if err := raw(t, w.cell.pool, func(ctx context.Context, q *tenancydb.Queries) error {
		r, err := q.GetOrganizationByID(ctx, o.ID())
		names = r.Erasers
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return names
}

func TestAServerThatLacksARecordedParticipantDeletesNoRow(t *testing.T) {
	var calls []string
	keys := &part{name: "keys", calls: &calls}
	blob := &part{name: "blob", calls: &calls}
	w := worldWith(t, keys, blob)
	seedWidgets(t, w.a, 4)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if got := recorded(t, w, w.a); !slices.Equal(got, []string{"keys", "blob"}) {
		t.Fatalf("the deletion recorded %v, want the cell's participants in order", got)
	}
	if got := recorded(t, w, w.b); len(got) != 0 {
		t.Fatalf("an Organization not being deleted records %v", got)
	}
	// Another server of the cell, wired without blob.
	without := cellWith(t, w.cell.pool, nil, keys)
	calls = nil
	res, err := without.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if !errors.Is(err, ErrParticipantMissing) || res.Removed != 0 || res.Done || len(calls) != 0 {
		t.Fatalf("a sweep by a server without a recorded participant: %+v, %v, asked %v", res, err, calls)
	}
	if got := rowsLeft(t, w, w.a); got != 4 {
		t.Fatalf("%d rows left, want 4", got)
	}
	assertState(t, w, w.a, Deleting)
	// A server with one more, added later, asks it too: a part added later can only erase more.
	later := &part{name: "later", calls: &calls}
	with := &world{cell: cellWith(t, w.cell.pool, nil, keys, blob, later), url: w.url, a: w.a, b: w.b}
	assertSweepFinishes(t, with, 4, 0)
	if want := []string{"erase keys", "erase blob", "erase later"}; !slices.Equal(calls, want) {
		t.Fatalf("asked %v, want %v", calls, want)
	}
}

func TestAnOrganizationThatBeganDeletingWithNoParticipantsSweepsAsBefore(t *testing.T) {
	w := worldWith(t)
	seedWidgets(t, w.a, 3)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if got := recorded(t, w, w.a); len(got) != 0 {
		t.Fatalf("a cell with no participants recorded %v", got)
	}
	var calls []string
	assertSweepFinishes(t, &world{cell: cellWith(t, w.cell.pool, nil, &part{name: "keys", calls: &calls}), url: w.url, a: w.a, b: w.b}, 3, 0)
	if !slices.Equal(calls, []string{"erase keys"}) {
		t.Fatalf("asked %v", calls)
	}
}

// adder is a participant that breaks the rule: it adds a row of the Organization every time it is asked to erase.
type adder struct{ t *testing.T }

func (adder) Name() string                        { return "adder" }
func (adder) Refuse(context.Context, Scope) error { return nil }
func (a adder) Erase(ctx context.Context, e *Erasure) (bool, error) {
	err := e.InOrg(ctx, Options{}, func(ctx context.Context, tx Tx) error {
		_, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: e.Organization(), ID: newID(a.t), Name: "late"})
		return err
	})
	return err == nil, err
}

func TestAParticipantThatAddsARowOnEveryEraseLeavesNoneBehindTheSweep(t *testing.T) {
	w := worldWith(t, adder{t: t})
	seedWidgets(t, w.a, 2)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	watch := testlib.Watch(t, w.url)
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if err != nil || !res.Done || res.Removed != 3 {
		t.Fatalf("the sweep: %+v, %v: want the two rows and the one added", res, err)
	}
	// Only A had rows: the table, read past the wall, is empty.
	if doc := watch.RowVersions(t.Context(), "fixture", "widgets"); strings.Contains(doc, "<place>") {
		t.Fatalf("a row is left after the sweep was done: %s", doc)
	}
}

func TestAZeroErasureOpensNoDoor(t *testing.T) {
	fn := func(context.Context, Tx) error { return nil }
	if err := (&Erasure{}).InOrg(t.Context(), Options{}, fn); !errors.Is(err, ErrNoCell) {
		t.Errorf("a zero erasure: %v, want ErrNoCell", err)
	}
	var none *Erasure
	if err := none.InOrg(t.Context(), Options{}, fn); !errors.Is(err, ErrNoCell) {
		t.Errorf("a nil erasure: %v, want ErrNoCell", err)
	}
	if none.Organization() != uuid.Nil {
		t.Error("a nil erasure names an Organization")
	}
}

// finisher is a participant that also wants to know when the Organization is gone.
type finisher struct {
	part
	fail error
}

func (f *finisher) Finished(_ context.Context, id uuid.UUID) error {
	*f.calls = append(*f.calls, "finished "+f.name+" "+id.String())
	return f.fail
}

func TestFinishersAreToldOnceTheOrganizationIsDeletedAndAgainUntilTheyAgree(t *testing.T) {
	var calls []string
	boom := errors.New("the index did not answer")
	first := &finisher{part: part{name: "keys", calls: &calls}}
	plain := &part{name: "blob", calls: &calls}
	last := &finisher{part: part{name: "index", calls: &calls}, fail: boom}
	w := worldWith(t, first, plain, last)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	calls = nil
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if !errors.Is(err, boom) || !res.Done {
		t.Fatalf("a sweep whose finisher failed: %+v, %v: want Done and the failure", res, err)
	}
	a := w.a.ID().String()
	if want := []string{"erase keys", "erase blob", "erase index", "finished keys " + a, "finished index " + a}; !slices.Equal(calls, want) {
		t.Fatalf("asked %v, want %v", calls, want)
	}
	assertState(t, w, w.a, Deleted)
	calls = nil
	last.fail = nil
	if res, err = w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{}); err != nil || !res.Done {
		t.Fatalf("the sweep again: %+v, %v", res, err)
	}
	if want := []string{"finished keys " + a, "finished index " + a}; !slices.Equal(calls, want) {
		t.Fatalf("the sweep of a deleted Organization asked %v, want %v", calls, want)
	}
}
