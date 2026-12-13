package records_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

var (
	fakeStart = time.Date(2020, 3, 4, 5, 6, 7, 8000, time.UTC)
	person    = uuid.MustParse("0192a3b4-3333-7000-8000-000000000004")
	thing     = uuid.MustParse("0192a3b4-4444-7000-8000-000000000005")
)

const tombstoned entry.Kind = "blob.object.tombstoned"

// declare puts the kinds the tests write in a registry.
func declare(t testing.TB, reg *entry.Registry) {
	t.Helper()
	err := reg.Declare("blob", entry.Spec{Kind: tombstoned, Explain: "An object was marked for removal.", Fields: []entry.Field{
		{Name: "store", Type: entry.FieldString, Max: 32}, {Name: "bytes", Type: entry.FieldInt}, {Name: "held", Type: entry.FieldBool},
		{Name: "session", Type: entry.FieldUUID}, {Name: "until", Type: entry.FieldTime},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err = reg.Declare("hold", entry.Spec{Kind: "hold.placed", Explain: "A hold was placed.", Controlled: true}); err != nil {
		t.Fatal(err)
	}
}

// ids makes the ids of entries in the order they are asked for, so a test can compare two runs and read the ledger back in order.
func ids() func() (uuid.UUID, error) {
	n := 0
	return func() (uuid.UUID, error) {
		n++
		return uuid.UUID{0: 0x01, 1: 0x92, 6: 0x70, 8: 0x80, 14: byte(n >> 8 & 0xff), 15: byte(n & 0xff)}, nil
	}
}

type world struct {
	newOrg func(t *testing.T, name string) tenancy.Scope
	url    string
	rec    *records.Recorder
	reg    *entry.Registry
	a, b   tenancy.Scope
}

// catalogIn reads the catalogue in a read-only transaction of the scope's Organization: the catalogue is the same from any.
func catalogIn(scope tenancy.Scope) records.Catalog {
	return func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, fn)
	}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cell, url := wall.NewCellAt(t, wall.SourceOf(example.Name, example.Migrations()))
	reg := entry.NewRegistry()
	declare(t, reg)
	a, b := wall.NewOrganization(t, cell, "ledger-a"), wall.NewOrganization(t, cell, "ledger-b")
	rec, err := records.New(t.Context(), reg, catalogIn(a), entry.WithClock(clock.NewFake(fakeStart)), entry.WithIDs(ids()))
	if err != nil {
		t.Fatal(err)
	}
	return &world{newOrg: func(t *testing.T, name string) tenancy.Scope { return wall.NewOrganization(t, cell, name) }, url: url, rec: rec, reg: reg, a: a, b: b}
}

func actorCtx(ctx context.Context) context.Context {
	return entry.WithCall(entry.WithActor(ctx, entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}), entry.Call{Operation: "blob.object.delete", Method: "DELETE", Request: "r-1"})
}

func tombstone(facts map[string]any) entry.Entry {
	return entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "blob.object", ID: thing}, Facts: facts}
}

// searchable is the query over the months that can be searched now (the database records entries at its own time).
func searchable(q records.Query) records.Query {
	q.From, q.Until = records.SearchWindow(time.Now())
	return q
}

// trail reads one page of the scope's Organization, newest first: in the window that can be searched now (the database records
// entries at its own time, not the test's clock) when the query names none.
func (*world) trail(t *testing.T, scope tenancy.Scope, q records.Query) []entry.Row {
	t.Helper()
	if q.From.IsZero() {
		q = searchable(q)
	}
	var out []entry.Row
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = records.List(ctx, tx, scope, q)
		return err
	})
	if err != nil {
		t.Fatalf("read the trail: %v", err)
	}
	return out
}

func (w *world) record(t *testing.T, scope tenancy.Scope, e entry.Entry) error {
	t.Helper()
	return tenancy.InOrg(actorCtx(t.Context()), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.rec.Record(ctx, tx, scope, e)
	})
}

func TestAnEntryIsWrittenWithTheActorTheCallAndTheClockOfTheWriter(t *testing.T) {
	w := newWorld(t)
	until := time.Date(2027, 1, 2, 3, 4, 5, 6000, time.UTC)
	if err := w.record(t, w.a, tombstone(map[string]any{"store": "main", "bytes": int64(9), "held": false, "until": until})); err != nil {
		t.Fatal(err)
	}
	got := w.trail(t, w.a, records.Query{})
	if len(got) != 1 {
		t.Fatalf("%d entries", len(got))
	}
	r := got[0]
	checkFields(t, w, r)
	checkTimes(t, w, r)
	if sum, err := r.ComputeSum(); err != nil || string(sum) != string(r.Sum) {
		t.Errorf("the stored sum is not the sum of the stored entry: %v", err)
	}
	if n := len(w.trail(t, w.b, records.Query{})); n != 0 {
		t.Errorf("the other Organization sees %d entries", n)
	}
}

// checkFields holds the entry to what the context, the call and the declaration gave it.
func checkFields(t *testing.T, w *world, r entry.Row) {
	t.Helper()
	if r.OrgID != w.a.Organization().ID() || r.Kind != tombstoned || r.Outcome != entry.Succeeded || r.Actor.Ref != person || r.Actor.Kind != entry.ActorPerson ||
		r.Actor.Via != entry.ViaSession || r.Operation != "blob.object.delete" || r.Request != "r-1" || r.Target != (entry.Ref{Kind: "blob.object", ID: thing}) {
		t.Errorf("the entry is %+v", r)
	}
	if string(r.Facts) != `{"bytes":9,"held":false,"store":"main","until":"2027-01-02T03:04:05.000006Z"}` {
		t.Errorf("facts %s", r.Facts)
	}
}

// checkTimes holds the two clocks apart: the writer's says when it happened, the database's says which month it belongs to.
func checkTimes(t *testing.T, w *world, r entry.Row) {
	t.Helper()
	if !r.At.Equal(fakeStart.Truncate(time.Microsecond)) {
		t.Errorf("at %v is not the clock's %v", r.At, fakeStart)
	}
	// The bounds around the writer's time (in 2020, where no partition exists) hold nothing, and the bounds around txn_at hold the entry.
	if r.TxnAt.Year() < 2026 || r.TxnAt.Equal(r.At) {
		t.Errorf("txn_at %v is not the database's time", r.TxnAt)
	}
	if n := len(w.trail(t, w.a, records.Query{From: fakeStart.Add(-time.Hour), Until: fakeStart.Add(time.Hour)})); n != 0 {
		t.Errorf("the writer's time found %d entries", n)
	}
	if n := len(w.trail(t, w.a, records.Query{From: r.TxnAt, Until: r.TxnAt.Add(time.Microsecond)})); n != 1 {
		t.Errorf("the database's time found %d entries", n)
	}
}

func TestAFailedRecordRollsTheCallersChangeBack(t *testing.T) {
	w := newWorld(t)
	var noteID uuid.UUID
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		noteID = uuid.New()
		if _, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: w.a.Organization().ID(), ID: noteID, Body: "the change"}); err != nil {
			return err
		}
		return w.rec.Record(ctx, tx, w.a, entry.Entry{Kind: "blob.undeclared", Target: entry.Ref{Kind: "x", ID: thing}})
	})
	if !errors.Is(err, entry.ErrUndeclared) {
		t.Fatalf("got %v", err)
	}
	gerr := tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := notesdb.New(tx).GetNote(ctx, notesdb.GetNoteParams{OrgID: w.a.Organization().ID(), ID: noteID})
		return err
	})
	if !tenancy.IsNoRows(gerr) {
		t.Errorf("the change survived its failed record: %v", gerr)
	}
	if n := len(w.trail(t, w.a, records.Query{})); n != 0 {
		t.Errorf("%d entries", n)
	}
}

func TestARolledBackChangeLeavesNoEntry(t *testing.T) {
	w := newWorld(t)
	boom := errors.New("the work failed after the record")
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if rerr := w.rec.Record(ctx, tx, w.a, tombstone(nil)); rerr != nil {
			return rerr
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if n := len(w.trail(t, w.a, records.Query{})); n != 0 {
		t.Errorf("a rolled-back change left %d entries", n)
	}
	if err = w.record(t, w.a, tombstone(nil)); err != nil {
		t.Fatal(err)
	}
	if n := len(w.trail(t, w.a, records.Query{})); n != 1 {
		t.Errorf("a committed change left %d entries", n)
	}
}

func TestRecordOutsideATransactionOrForAnotherOrganizationIsRefused(t *testing.T) {
	w := newWorld(t)
	if err := w.rec.Record(actorCtx(t.Context()), nil, w.a, tombstone(nil)); !errors.Is(err, entry.ErrNotInTx) {
		t.Errorf("no transaction: %v", err)
	}
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.rec.Record(ctx, tx, w.b, tombstone(nil))
	})
	if !errors.Is(err, entry.ErrWrongOrganization) {
		t.Errorf("another Organization's scope: %v", err)
	}
	for _, s := range []tenancy.Scope{w.a, w.b} {
		if n := len(w.trail(t, s, records.Query{})); n != 0 {
			t.Errorf("a refusal left %d entries", n)
		}
	}
}

func TestWhatIsRefusedLeavesNothingBehind(t *testing.T) {
	w := newWorld(t)
	for name, c := range map[string]struct {
		e    entry.Entry
		want error
	}{
		"an undeclared kind":   {entry.Entry{Kind: "blob.nothing", Target: entry.Ref{Kind: "x", ID: thing}}, entry.ErrUndeclared},
		"an undeclared fact":   {tombstone(map[string]any{"colour": "red"}), entry.ErrNotAllowedField},
		"a wrongly typed fact": {tombstone(map[string]any{"bytes": "9"}), entry.ErrNotAllowedField},
		"a private field":      {entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x", ID: thing}, Private: map[string]any{"a": "b"}}, entry.ErrPrivateNotAvailable},
		"a subject":            {entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x", ID: thing}, Subject: person}, entry.ErrPrivateNotAvailable},
		"a change":             {entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x", ID: thing}, Change: person}, entry.ErrControlledNotAvailable},
		"a controlled kind":    {entry.Entry{Kind: "hold.placed", Target: entry.Ref{Kind: "x", ID: thing}}, entry.ErrControlledNotAvailable},
		"a target with no id":  {entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x"}}, entry.ErrBadEntry},
	} {
		if err := w.record(t, w.a, c.e); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	if err := w.record(t, w.a, entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "x", ID: thing}, Private: map[string]any{"a": "b"}}); errors.Is(err, entry.ErrControlledNotAvailable) {
		t.Error("private fields and change control are told apart by the error")
	}
	// No actor in the context: the writer is never anonymous.
	err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.rec.Record(ctx, tx, w.a, tombstone(nil)) })
	if !errors.Is(err, entry.ErrNoActor) {
		t.Errorf("no actor: %v", err)
	}
	if n := len(w.trail(t, w.a, records.Query{})); n != 0 {
		t.Errorf("refusals left %d entries", n)
	}
	if n := entry.Outcome("").Resolved(); n != entry.Succeeded {
		t.Error("the zero outcome is not succeeded")
	}
}

func TestEndCallWritesOneCallEntryAndRefusesACallWithNoOperation(t *testing.T) {
	w := newWorld(t)
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.rec.EndCall(ctx, tx, w.a)
	})
	if err != nil {
		t.Fatal(err)
	}
	got := w.trail(t, w.a, records.Query{})
	if len(got) != 1 || got[0].Kind != entry.CallKind || got[0].Target != entry.TargetOfCall(w.a.Organization().ID()) || got[0].Operation != "blob.object.delete" || string(got[0].Facts) != "{}" {
		t.Errorf("entries %+v", got)
	}
	noCall := entry.WithActor(t.Context(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	err = tenancy.InOrg(noCall, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.rec.EndCall(ctx, tx, w.a) })
	if !errors.Is(err, entry.ErrNoCall) {
		t.Errorf("a call with no call: %v", err)
	}
	unnamed := entry.WithCall(noCall, entry.Call{Method: "session", Request: "r-2"})
	err = tenancy.InOrg(unnamed, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.rec.EndCall(ctx, tx, w.a) })
	if !errors.Is(err, entry.ErrNoCall) {
		t.Errorf("a call with no operation: %v", err)
	}
}

func TestTheTrailIsReadByTargetActorKindAndTimeInPages(t *testing.T) {
	w := newWorld(t)
	other, otherActor := uuid.MustParse("0192a3b4-4444-7000-8000-0000000000aa"), uuid.MustParse("0192a3b4-3333-7000-8000-0000000000bb")
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for i := range 5 {
			if err := w.rec.Record(ctx, tx, w.a, tombstone(map[string]any{"bytes": int64(i)})); err != nil {
				return err
			}
		}
		ctx = entry.WithActor(ctx, entry.Actor{Kind: entry.ActorService, Ref: otherActor, Via: entry.ViaToken})
		return w.rec.Record(ctx, tx, w.a, entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "blob.object", ID: other}, Outcome: entry.Denied})
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := len(w.trail(t, w.a, records.Query{})); n != 6 {
		t.Errorf("the trail has %d", n)
	}
	if n := len(w.trail(t, w.a, records.Query{Target: thing})); n != 5 {
		t.Errorf("by target: %d", n)
	}
	if got := w.trail(t, w.a, records.Query{Actor: otherActor}); len(got) != 1 || got[0].Outcome != entry.Denied || got[0].Target.ID != other {
		t.Errorf("by actor: %+v", got)
	}
	if n := len(w.trail(t, w.a, records.Query{Kind: tombstoned})); n != 6 {
		t.Errorf("by kind: %d", n)
	}
	if n := len(w.trail(t, w.a, records.Query{Kind: "blob.nothing"})); n != 0 {
		t.Errorf("by another kind: %d", n)
	}
	seen := pagesOfTarget(t, w)
	if len(seen) != 5 || !slices.IsSortedFunc(seen, func(a, b uuid.UUID) int { return strings.Compare(b.String(), a.String()) }) {
		t.Errorf("the pages hold %v", seen)
	}
	err = tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, lerr := records.List(ctx, tx, w.a, searchable(records.Query{Target: thing, Kind: tombstoned}))
		return lerr
	})
	if !errors.Is(err, records.ErrBadQuery) {
		t.Errorf("two filters at once: %v", err)
	}
}

// pagesOfTarget reads the history of the target in pages of two, newest first.
func pagesOfTarget(t *testing.T, w *world) []uuid.UUID {
	t.Helper()
	var seen []uuid.UUID
	var after *records.Position
	for {
		page := w.trail(t, w.a, records.Query{Target: thing, After: after, Limit: 2})
		for _, r := range page {
			seen = append(seen, r.ID)
		}
		if len(page) < 2 {
			return seen
		}
		after = &records.Position{At: page[len(page)-1].TxnAt, ID: page[len(page)-1].ID}
	}
}

func TestNewRefusesNoClock(t *testing.T) {
	if _, err := records.New(t.Context(), entry.NewRegistry(), noCatalog); !errors.Is(err, records.ErrNoClock) {
		t.Errorf("got %v", err)
	}
}

func TestNewRefusesNoRegistry(t *testing.T) {
	if _, err := records.New(t.Context(), nil, noCatalog, entry.WithClock(clock.NewFake(fakeStart))); !errors.Is(err, records.ErrNoRegistry) {
		t.Errorf("got %v", err)
	}
}

func TestNewRefusesNoCatalog(t *testing.T) {
	if _, err := records.New(t.Context(), entry.NewRegistry(), nil, entry.WithClock(clock.NewFake(fakeStart))); !errors.Is(err, records.ErrNoCatalog) {
		t.Errorf("got %v", err)
	}
}

// noCatalog is a catalogue for the tests that are refused before it is read: reading it is an error.
func noCatalog(context.Context, func(ctx context.Context, tx tenancy.Tx) error) error {
	return errors.New("the catalogue was read")
}
