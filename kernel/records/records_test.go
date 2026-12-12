package records_test

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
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
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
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
		return uuid.UUID{0: 0x01, 1: 0x92, 6: 0x70, 8: 0x80, 14: byte(n >> 8), 15: byte(n)}, nil
	}
}

type world struct {
	cell *admin.Cell
	url  string
	rec  *records.Recorder
	reg  *entry.Registry
	a, b tenancy.Scope
}

func newWorld(t *testing.T) *world {
	t.Helper()
	cell, url := wall.NewCellAt(t, wall.SourceOf(example.Name, example.Migrations()))
	reg := entry.NewRegistry()
	declare(t, reg)
	rec, err := records.New(reg, entry.WithClock(clock.NewFake(fakeStart)), entry.WithIDs(ids()))
	if err != nil {
		t.Fatal(err)
	}
	return &world{cell: cell, url: url, rec: rec, reg: reg, a: wall.NewOrganization(t, cell, "ledger-a"), b: wall.NewOrganization(t, cell, "ledger-b")}
}

func actorCtx(ctx context.Context) context.Context {
	return entry.WithCall(entry.WithActor(ctx, entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}), entry.Call{Operation: "blob.object.delete", Method: "DELETE", Request: "r-1"})
}

func tombstone(facts map[string]any) entry.Entry {
	return entry.Entry{Kind: tombstoned, Target: entry.Ref{Kind: "blob.object", ID: thing}, Facts: facts}
}

// trail reads every entry of the scope's Organization, newest first.
func (w *world) trail(t *testing.T, scope tenancy.Scope, q records.Query) []entry.Row {
	t.Helper()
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

func TestTheWallSuitePassesTheLedger(t *testing.T) {
	wall.Run(t, wall.Module[recordsdb.Queries]{
		Name:   "kernel",
		Tables: []string{"record_entries"},
		New:    func(tx tenancy.Tx) *recordsdb.Queries { return recordsdb.New(tx) },
		Calls:  recordsCalls(),
		Seed: func(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, tag string) error {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			return q.InsertEntry(ctx, insertParams(org, id, tag))
		},
		Tune: func(_ string, params any) {
			switch p := params.(type) {
			case *recordsdb.InsertEntryParams:
				*p = insertParams(p.OrgID, p.ID, "probe")
			case *recordsdb.ListEntriesParams:
				p.BeforeID, p.FromAt, p.UntilAt, p.PageSize = lastID, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfTargetParams:
				p.BeforeID, p.FromAt, p.UntilAt, p.PageSize = lastID, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfActorParams:
				p.BeforeID, p.FromAt, p.UntilAt, p.PageSize = lastID, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			case *recordsdb.ListEntriesOfKindParams:
				p.BeforeID, p.FromAt, p.UntilAt, p.PageSize = lastID, time.Unix(0, 0).UTC(), fakeStart.AddDate(100, 0, 0), 100
			}
		},
	})
}

var lastID = uuid.MustParse("ffffffff-ffff-ffff-ffff-ffffffffffff")

// insertParams is a valid entry for the wall suite to write; tag is in its text so one Organization's rows can be told from another's.
func insertParams(org, id uuid.UUID, tag string) recordsdb.InsertEntryParams {
	actor := uuid.NewSHA1(org, []byte(tag))
	return recordsdb.InsertEntryParams{
		OrgID: org, ID: id, HappenedAt: fakeStart, Kind: "wall.probe.seeded", Outcome: "succeeded", ActorKind: "person", ActorRef: &actor, Via: "session",
		TargetKind: "wall.probe", TargetID: uuid.NewSHA1(org, []byte("target"+tag)), Facts: []byte(`{"tag":"` + tag + `"}`), EntrySum: make([]byte, 32),
	}
}

// The call table is kept by hand in a test file (tools/walltable writes it only for a module's queries); this test fails when a
// query is added to the package and left out of the table.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	files, err := os.ReadDir("internal/recordsdb")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var methods []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") {
			continue
		}
		parsed, perr := parser.ParseFile(fset, "internal/recordsdb/"+f.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		methods = append(methods, queryMethods(parsed)...)
	}
	var named []string
	for _, c := range recordsCalls().Calls {
		named = append(named, c.Name)
	}
	slices.Sort(methods)
	slices.Sort(named)
	if len(methods) == 0 || !slices.Equal(methods, named) {
		t.Errorf("the package has the queries %v, the table names %v", methods, named)
	}
}

// queryMethods are the exported methods of Queries in a file, but for WithTx, which runs no statement.
func queryMethods(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || !fn.Name.IsExported() || fn.Name.Name == "WithTx" {
			continue
		}
		if star, isStar := fn.Recv.List[0].Type.(*ast.StarExpr); isStar {
			if id, isID := star.X.(*ast.Ident); isID && id.Name == "Queries" {
				out = append(out, fn.Name.Name)
			}
		}
	}
	return out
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
	if r.OrgID != w.a.Organization().ID() || r.Kind != tombstoned || r.Outcome != entry.Succeeded || r.Actor.Ref != person || r.Actor.Kind != entry.ActorPerson ||
		r.Actor.Via != entry.ViaSession || r.Operation != "blob.object.delete" || r.Request != "r-1" || r.Target != (entry.Ref{Kind: "blob.object", ID: thing}) {
		t.Errorf("the entry is %+v", r)
	}
	if string(r.Facts) != `{"bytes":9,"held":false,"store":"main","until":"2027-01-02T03:04:05.000006Z"}` {
		t.Errorf("facts %s", r.Facts)
	}
	if !r.At.Equal(fakeStart.Truncate(time.Microsecond)) {
		t.Errorf("at %v is not the clock's %v", r.At, fakeStart)
	}
	// The database's clock, not the writer's, says which month the entry belongs to: the bounds around the writer's time (in
	// 2020, where no partition exists) hold nothing, and the bounds around txn_at hold the entry.
	if r.TxnAt.Year() < 2026 || r.TxnAt.Equal(r.At) {
		t.Errorf("txn_at %v is not the database's time", r.TxnAt)
	}
	if n := len(w.trail(t, w.a, records.Query{From: fakeStart.Add(-time.Hour), Until: fakeStart.Add(time.Hour)})); n != 0 {
		t.Errorf("the writer's time found %d entries", n)
	}
	if n := len(w.trail(t, w.a, records.Query{From: r.TxnAt, Until: r.TxnAt.Add(time.Microsecond)})); n != 1 {
		t.Errorf("the database's time found %d entries", n)
	}
	if sum, err := r.ComputeSum(); err != nil || string(sum) != string(r.Sum) {
		t.Errorf("the stored sum is not the sum of the stored entry: %v", err)
	}
	if n := len(w.trail(t, w.b, records.Query{})); n != 0 {
		t.Errorf("the other Organization sees %d entries", n)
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
	if _, gerr := example.Get(t.Context(), w.a, noteID); !tenancy.IsNoRows(gerr) {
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
	// A transaction bound to no Organization (global work) is not one the ledger writes in.
	err = admin.Global(t.Context(), w.cell, "test.unbound", func(ctx context.Context, tx tenancy.Tx) error {
		return w.rec.Record(actorCtx(ctx), tx, w.a, tombstone(nil))
	})
	if !errors.Is(err, entry.ErrWrongOrganization) {
		t.Errorf("a transaction bound to nobody: %v", err)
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

func TestEndCallWritesOneCallEntryWhenTheCallChangedAndNothingWhenItDidNot(t *testing.T) {
	w := newWorld(t)
	for _, changed := range []bool{false, true} {
		err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return w.rec.EndCall(ctx, tx, w.a, changed)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	got := w.trail(t, w.a, records.Query{})
	if len(got) != 1 || got[0].Kind != entry.CallKind || got[0].Target != entry.TargetOfCall(w.a.Organization().ID()) || got[0].Operation != "blob.object.delete" || string(got[0].Facts) != "{}" {
		t.Errorf("entries %+v", got)
	}
	noCall := entry.WithActor(t.Context(), entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	err := tenancy.InOrg(noCall, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return w.rec.EndCall(ctx, tx, w.a, true) })
	if !errors.Is(err, entry.ErrNoCall) {
		t.Errorf("a call with no call: %v", err)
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
	// Newest first, in pages, no entry twice and none left out.
	var seen []uuid.UUID
	for before := uuid.Nil; ; {
		page := w.trail(t, w.a, records.Query{Target: thing, Before: before, Limit: 2})
		for _, r := range page {
			seen = append(seen, r.ID)
		}
		if len(page) < 2 {
			break
		}
		before = page[len(page)-1].ID
	}
	if len(seen) != 5 || !slices.IsSortedFunc(seen, func(a, b uuid.UUID) int { return strings.Compare(b.String(), a.String()) }) {
		t.Errorf("the pages hold %v", seen)
	}
	err = tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		_, lerr := records.List(ctx, tx, w.a, records.Query{Target: thing, Kind: tombstoned})
		return lerr
	})
	if !errors.Is(err, records.ErrBadQuery) {
		t.Errorf("two filters at once: %v", err)
	}
}

func TestNewRefusesNoRegistry(t *testing.T) {
	if _, err := records.New(nil); !errors.Is(err, records.ErrNoRegistry) {
		t.Errorf("got %v", err)
	}
}
