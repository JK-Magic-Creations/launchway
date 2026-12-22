package core

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// errHeld is what the test's participant refuses a deletion with.
var errHeld = errors.New("held")

// part is a participant a test steers: it refuses while refuse is set, says it has erased once left reaches zero, and keeps
// what it was asked and what it saw through the doors it was given.
type part struct {
	name   string
	refuse error
	left   int
	fail   error
	calls  *[]string
	// sawAtRefusal and sawAtErase are how many widgets the Organization held when the participant looked.
	sawAtRefusal, sawAtErase int64
}

func (p *part) Name() string { return p.name }

func (p *part) Refuse(ctx context.Context, scope Scope) error {
	*p.calls = append(*p.calls, "refuse "+p.name)
	err := InOrg(ctx, scope, Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
		p.sawAtRefusal, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	if err != nil || p.refuse == nil {
		return err
	}
	return Refused(p.refuse)
}

func (p *part) Erase(ctx context.Context, e *Erasure) (bool, error) {
	*p.calls = append(*p.calls, "erase "+p.name)
	if p.fail != nil {
		return false, p.fail
	}
	err := e.InOrg(ctx, Options{ReadOnly: true}, func(ctx context.Context, tx Tx) (err error) {
		p.sawAtErase, err = fixturedb.New(tx).CountVisibleWidgets(ctx)
		return err
	})
	if err != nil {
		return false, err
	}
	if p.left > 0 {
		p.left--
		return false, nil
	}
	return true, nil
}

// worldWith is a world whose cell has these participants.
func worldWith(t *testing.T, parts ...Participant) *world {
	t.Helper()
	return worldOn(t, data.Config{LockTimeout: 400 * time.Millisecond}, parts...)
}

// worldOn is a world whose pool is made from cfg (its address filled in) and whose cell has these participants.
func worldOn(t *testing.T, cfg data.Config, parts ...Participant) *world {
	t.Helper()
	cfg.URL = testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	cell := cellWith(t, pool, nil, parts...)
	return &world{cell: cell, url: cfg.URL, a: mustCreate(t, cell, "alpha"), b: mustCreate(t, cell, "bravo")}
}

// cellWith is a cell named c1 on these pools with these participants: a second server of the same cell when the pool is
// another world's.
func cellWith(t *testing.T, pool, readPool *data.Pool, parts ...Participant) *Cell {
	t.Helper()
	cell, err := New(Config{Name: "c1", Pool: pool, ReadPool: readPool, Clock: clock.NewFake(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)), Participants: parts})
	if err != nil {
		t.Fatal(err)
	}
	return cell
}

type namedOnly struct {
	Participant
	name string
}

func (n namedOnly) Name() string { return n.name }

func TestNewRefusesAParticipantItCannotTell(t *testing.T) {
	pool := testlib.DataPool(t)
	for name, parts := range map[string][]Participant{
		"no participant":    {nil},
		"no name":           {namedOnly{name: ""}},
		"the same name":     {namedOnly{name: "blob"}, namedOnly{name: "blob"}},
		"not in grammar":    {namedOnly{name: "Blob Store"}},
		"one good, one not": {namedOnly{name: "keys"}, nil},
	} {
		_, err := New(Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Unix(0, 0)), Participants: parts})
		if !errors.Is(err, ErrBadParticipant) {
			t.Errorf("%s: %v, want ErrBadParticipant", name, err)
		}
	}
}

// A cell says which participants it lists, by name, and a cell with none lists none.
func TestACellSaysWhichParticipantsItLists(t *testing.T) {
	pool := testlib.DataPool(t)
	cell := cellWith(t, pool, nil, namedOnly{name: "keys"}, namedOnly{name: "bytes"})
	for name, want := range map[string]bool{"keys": true, "bytes": true, "byte": false, "": false} {
		if got := cell.Participates(name); got != want {
			t.Errorf("Participates(%q) = %v", name, got)
		}
	}
	if cellWith(t, pool, nil).Participates("keys") {
		t.Error("a cell with no participants lists one")
	}
	var none *Cell
	if none.Participates("keys") {
		t.Error("a nil cell lists a participant")
	}
}

// first is a participant that must erase before every other.
type first struct{ namedOnly }

func (first) ErasesFirst() {}

// A participant that must erase first (an Organization's keys) is refused anywhere else in the list: a cell with it in the wrong
// place cannot be made, so a deletion cannot run in the wrong order.
func TestNewRefusesAParticipantThatMustBeFirstAnywhereElse(t *testing.T) {
	pool := testlib.DataPool(t)
	keys, blobs := first{namedOnly{name: "keys"}}, namedOnly{name: "blobs"}
	for name, c := range map[string]struct {
		parts []Participant
		ok    bool
	}{
		"first":              {[]Participant{keys, blobs}, true},
		"alone":              {[]Participant{keys}, true},
		"second":             {[]Participant{blobs, keys}, false},
		"two that are first": {[]Participant{keys, first{namedOnly{name: "more-keys"}}}, false},
		// A wrapper (a decorator that logs or counts) hides the marker; the name it must keep, since the names are recorded with
		// every deletion, still says what it is.
		"wrapped, second":  {[]Participant{blobs, struct{ Participant }{first{namedOnly{name: FirstName}}}}, false},
		"named so, second": {[]Participant{blobs, namedOnly{name: FirstName}}, false},
		"wrapped, first":   {[]Participant{struct{ Participant }{first{namedOnly{name: FirstName}}}, blobs}, true},
	} {
		_, err := New(Config{Name: "c1", Pool: pool, Clock: clock.NewFake(time.Unix(0, 0)), Participants: c.parts})
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, ErrBadParticipant)) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAParticipantRefusesTheDeletionAndNothingChanges(t *testing.T) {
	var calls []string
	keys := &part{name: "keys", calls: &calls}
	blob := &part{name: "blob", calls: &calls, refuse: errHeld}
	last := &part{name: "last", calls: &calls}
	w := worldWith(t, keys, blob, last)
	seedWidgets(t, w.a, 3)

	_, err := w.cell.BeginDeletion(t.Context(), w.a.ID())
	if !errors.Is(err, ErrDeletionRefused) || !errors.Is(err, errHeld) {
		t.Fatalf("a refused deletion: %v, want ErrDeletionRefused and the participant's reason", err)
	}
	if want := []string{"refuse keys", "refuse blob"}; !slices.Equal(calls, want) {
		t.Fatalf("asked %v, want %v: in order, and nobody after the one who refused", calls, want)
	}
	if blob.sawAtRefusal != 3 {
		t.Fatalf("the participant saw %d rows through the door while the deletion waited, want 3", blob.sawAtRefusal)
	}
	if o, gerr := w.cell.GetByID(t.Context(), w.a.ID()); gerr != nil || o.State() != Active {
		t.Fatalf("the Organization is %s after a refused deletion, %v", o.State(), gerr)
	}
	// It is still served for writing: the refusal left no lock and no state behind.
	widget(t, w.a, "after-the-refusal")

	// Once nothing refuses, the deletion begins; beginning it again asks nobody.
	blob.refuse = nil
	calls = nil
	if _, err = w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"refuse keys", "refuse blob", "refuse last"}; !slices.Equal(calls, want) {
		t.Fatalf("asked %v, want %v", calls, want)
	}
	calls = nil
	if _, err = w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil || len(calls) != 0 {
		t.Fatalf("beginning a deletion already begun: %v, asked %v", err, calls)
	}
}

func TestASuspendedOrganizationIsAskedTheSame(t *testing.T) {
	var calls []string
	blob := &part{name: "blob", calls: &calls, refuse: errHeld}
	w := worldWith(t, blob)
	if _, err := w.cell.Suspend(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); !errors.Is(err, ErrDeletionRefused) {
		t.Fatalf("a refused deletion of a suspended Organization: %v", err)
	}
	if o, gerr := w.cell.GetByID(t.Context(), w.a.ID()); gerr != nil || o.State() != Suspended {
		t.Fatalf("the Organization is %s, %v", o.State(), gerr)
	}
}

func TestTheSweepDeletesNoRowUntilEveryParticipantHasErased(t *testing.T) {
	var calls []string
	keys := &part{name: "keys", calls: &calls, left: 1}
	blob := &part{name: "blob", calls: &calls, left: 2}
	w := worldWith(t, keys, blob)
	seedWidgets(t, w.a, 7)
	seedWidgets(t, w.b, 4)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	calls = nil

	// keys is not done: blob is not asked, no row goes.
	steps := []struct {
		waiting string
		calls   []string
	}{
		{"keys", []string{"erase keys"}},
		{"blob", []string{"erase keys", "erase blob"}},
		{"blob", []string{"erase keys", "erase blob"}},
	}
	for i, step := range steps {
		calls = nil
		assertSweepWaits(t, w, i, step.waiting, 7)
		if !slices.Equal(calls, step.calls) {
			t.Fatalf("call %d asked %v, want %v", i, calls, step.calls)
		}
	}
	if blob.sawAtErase != 7 {
		t.Fatalf("the participant read %d rows of the Organization being deleted through its door, want 7", blob.sawAtErase)
	}

	assertSweepFinishes(t, w, 7, 4)
	// A deleted Organization is nobody's to erase again.
	calls = nil
	if res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{}); err != nil || !res.Done || len(calls) != 0 {
		t.Fatalf("a sweep of a deleted Organization: %+v, %v, asked %v", res, err, calls)
	}
}

// assertSweepWaits calls the sweep of A and checks it deleted nothing and waits for this participant.
func assertSweepWaits(t *testing.T, w *world, call int, waiting string, rows int64) {
	t.Helper()
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if err != nil || res.Done || res.Removed != 0 || res.Batches != 0 || res.Waiting != waiting {
		t.Fatalf("call %d: %+v, %v, want waiting for %s and nothing removed", call, res, err, waiting)
	}
	if got := rowsLeft(t, w, w.a); got != rows {
		t.Fatalf("call %d: %d rows left while a participant had not erased, want %d", call, got, rows)
	}
	if o, gerr := w.cell.GetByID(t.Context(), w.a.ID()); gerr != nil || o.State() != Deleting {
		t.Fatalf("call %d: the Organization is %s, %v", call, o.State(), gerr)
	}
}

// assertSweepFinishes calls the sweep of A once every participant has erased: A's rows go, A is deleted, B is as it was.
func assertSweepFinishes(t *testing.T, w *world, rowsOfA, rowsOfB int64) {
	t.Helper()
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if err != nil || !res.Done || res.Removed != rowsOfA || res.Waiting != "" {
		t.Fatalf("the call after everyone erased: %+v, %v", res, err)
	}
	if o, gerr := w.cell.GetByID(t.Context(), w.a.ID()); gerr != nil || o.State() != Deleted {
		t.Fatalf("the Organization is %s, %v", o.State(), gerr)
	}
	if got := visible(t, w.b, Options{ReadOnly: true}); got != rowsOfB {
		t.Fatalf("the other Organization holds %d rows, want %d", got, rowsOfB)
	}
}

func TestAParticipantThatFailsStopsTheSweepWithItsRowsInPlace(t *testing.T) {
	var calls []string
	boom := errors.New("the store is away")
	blob := &part{name: "blob", calls: &calls}
	w := worldWith(t, blob)
	seedWidgets(t, w.a, 5)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	blob.fail = boom
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if !errors.Is(err, boom) || res.Done || res.Removed != 0 {
		t.Fatalf("a sweep whose participant failed: %+v, %v", res, err)
	}
	if got := rowsLeft(t, w, w.a); got != 5 {
		t.Fatalf("%d rows left after a participant failed, want 5", got)
	}
}

func TestTheErasureDoorServesOnlyTheOrganizationBeingDeleted(t *testing.T) {
	w := worldWith(t)
	// B is active: the door of an erasure refuses it, so a participant handed an erasure cannot work on a live Organization.
	e := &Erasure{cell: w.cell, id: w.b.ID()}
	err := e.InOrg(t.Context(), Options{ReadOnly: true}, func(context.Context, Tx) error { return nil })
	if !errors.Is(err, ErrInvalidState) {
		t.Fatalf("an erasure's door on a live Organization: %v", err)
	}
	if e.Organization() != w.b.ID() || (&Erasure{}).Organization() != uuid.Nil {
		t.Fatal("an erasure names its Organization")
	}
}

// overtaken is a participant that, while the first sweep asks it to erase, lets a second sweep run the deletion to its end.
type overtaken struct {
	other func() (SweepResult, error)
}

func (*overtaken) Name() string                        { return "overtaken" }
func (*overtaken) Refuse(context.Context, Scope) error { return nil }

func (p *overtaken) Erase(context.Context, *Erasure) (bool, error) {
	other := p.other
	p.other = nil
	if other == nil {
		return true, nil
	}
	res, err := other()
	if err == nil && !res.Done {
		err = errHeld
	}
	return true, err
}

// Two sweeps of one Organization at once both end without an error: the one that is overtaken reads that the deletion is done.
func TestASweepOvertakenByAnotherSaysDone(t *testing.T) {
	p := &overtaken{}
	w := worldWith(t, p)
	seedWidgets(t, w.a, 3)
	if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
		t.Fatal(err)
	}
	p.other = func() (SweepResult, error) { return w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{}) }
	res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
	if err != nil || !res.Done {
		t.Errorf("the overtaken sweep: %+v, %v", res, err)
	}
}
