package work_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// reads is the example module's bookkeeping, as its manifest declares it.
var reads = work.Bookkeeping{Table: "example.reads", Reason: "a count of reads"}

type world struct {
	cell    *admin.Cell
	a       tenancy.Scope
	rec     *recordtest.MemoryRecorder
	checker *work.Checker
}

func newWorld(t testing.TB) *world {
	t.Helper()
	cell := wall.NewCell(t, wall.SourceOf(example.Name, example.Migrations()))
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(example.Name, example.Kinds()...); err != nil {
		t.Fatal(err)
	}
	return &world{cell: cell, a: wall.NewOrganization(t, cell, "acme"), rec: rec, checker: wall.Checker(t, cell, reads)}
}

// begin runs fn with a unit of the example module the way a kernel path does, and returns what the end of the unit found.
func (w *world) begin(ctx context.Context, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) (changed bool, err error) {
	return w.beginFor(ctx, example.Name, readOnly, fn)
}

// beginFor is begin with a unit of the module named.
func (w *world) beginFor(ctx context.Context, module string, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) (changed bool, err error) {
	ctx = actortest.Job(ctx, module+".tidy", uuid.New())
	err = w.rec.InOrg(ctx, w.a, w.checker.Unit(tenancy.Options{ReadOnly: readOnly}), func(ctx context.Context, tx tenancy.Tx) error {
		uctx, u, end, berr := work.Begin(ctx, work.Start{Scope: w.a, Tx: tx, Module: module, ReadOnly: readOnly, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())})
		if berr != nil {
			return berr
		}
		ferr := fn(uctx, u)
		end.Close()
		if ferr != nil {
			return ferr
		}
		changed, berr = end.Check(ctx)
		return berr
	})
	return changed, err
}

func (w *world) notes(t *testing.T) []example.Note {
	t.Helper()
	var out []example.Note
	if _, err := w.begin(t.Context(), true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = example.List(ctx, u, uuid.Nil, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// A unit whose transaction wrote a row of a table behind the wall that is not bookkeeping, and recorded nothing, does not commit:
// the end of the unit refuses it and names the table.
func TestAUnitThatChangedARowAndRecordedNothingDoesNotCommit(t *testing.T) {
	w := newWorld(t)
	_, err := w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		_, aerr := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "silent"})
		return aerr
	})
	var unrecorded *work.UnrecordedError
	if !errors.Is(err, work.ErrUnrecorded) || !errors.As(err, &unrecorded) || !slices.Equal(unrecorded.Tables, []string{"example.notes"}) {
		t.Fatalf("a silent change: %v", err)
	}
	if got := w.notes(t); len(got) != 0 {
		t.Errorf("the silent change committed: %+v", got)
	}
}

// A unit that recorded what it changed commits with its entry; one that changed only bookkeeping commits with none and is still
// a change; one that wrote nothing is no change and needs no entry.
func TestTheEndOfAUnitPassesWhatWasRecordedBookkeepingAndNothing(t *testing.T) {
	w := newWorld(t)
	var note example.Note
	changed, err := w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) (err error) {
		note, err = example.Add(ctx, u, "recorded")
		return err
	})
	if err != nil || !changed || len(w.rec.Entries()) != 1 {
		t.Fatalf("a recorded change: changed %v, %d entries, %v", changed, len(w.rec.Entries()), err)
	}
	changed, err = w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		_, gerr := example.Get(ctx, u, note.ID)
		return gerr
	})
	if err != nil || !changed || len(w.rec.Entries()) != 1 {
		t.Errorf("a change of bookkeeping: changed %v, %d entries, %v", changed, len(w.rec.Entries()), err)
	}
	var n int64
	changed, err = w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) (err error) {
		n, err = example.Reads(ctx, u, note.ID)
		return err
	})
	if err != nil || changed || n != 1 {
		t.Errorf("work that wrote nothing: changed %v, %d reads, %v", changed, n, err)
	}
}

// Only the unit's own entries clear it: an entry written in the unit's transaction by a path that does not count it (a recorder
// given another context) is a write of the ledger, which is no bookkeeping, and the unit is refused.
func TestAnEntryWrittenOutsideTheCountDoesNotClearTheUnit(t *testing.T) {
	w := newWorld(t)
	reg := entry.NewRegistry()
	if err := reg.Declare(example.Name, example.Kinds()...); err != nil {
		t.Fatal(err)
	}
	ledger, err := records.New(t.Context(), reg, wall.Housekeep(w.cell), entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	var changed bool
	err = tenancy.InOrg(t.Context(), w.a, w.checker.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
		_, u, end, berr := work.Begin(ctx, work.Start{Scope: w.a, Tx: tx, Module: example.Name, Recorder: ledger, Checker: w.checker, Clock: clock.NewFake(time.Now())})
		if berr != nil {
			return berr
		}
		// ctx, not the unit's: the entry is written and not counted.
		_, k, kerr := work.KernelOf(ctx, u)
		if kerr == nil {
			kerr = ledger.Record(actortest.Job(ctx, "example.tidy", uuid.New()), k.Tx, k.Scope, entry.Entry{Kind: example.KindNoteAdded, Target: entry.Ref{Kind: "example.note", ID: uuid.New()}})
		}
		end.Close()
		if kerr != nil {
			return kerr
		}
		changed, berr = end.Check(ctx)
		return berr
	})
	if !slices.Equal(unrecordedTables(err), []string{"kernel.record_entries"}) || changed {
		t.Errorf("an entry written outside the count: changed %v, %v", changed, err)
	}
}

// A unit lives as long as its work. Kept past its end (in a variable, as here), every use of it is refused, and so is every
// statement sent through the handle it gave; the same once its work's context ends; and the zero Unit, which no kernel path
// made, is ended from the start.
func TestAUnitCannotBeUsedAfterItsWork(t *testing.T) {
	w := newWorld(t)
	var kept *work.Unit
	var keptTx tenancy.Tx
	if _, err := w.begin(t.Context(), false, func(_ context.Context, u *work.Unit) error {
		kept, keptTx = u, u.Tx()
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	_, execErr := notesdb.New(keptTx).RenameNote(ctx, notesdb.RenameNoteParams{OrgID: kept.Organization(), ID: uuid.New(), Body: "x"})
	_, queryErr := notesdb.New(kept.Tx()).ListNotes(ctx, notesdb.ListNotesParams{OrgID: kept.Organization(), PageSize: 1})
	_, rowErr := notesdb.New(kept.Tx()).GetNote(ctx, notesdb.GetNoteParams{OrgID: kept.Organization(), ID: uuid.New()})
	recordErr := kept.Record(ctx, entry.Entry{Kind: example.KindNoteAdded, Target: entry.Ref{Kind: "example.note", ID: uuid.New()}})
	_, _, kernelErr := work.KernelOf(ctx, kept)
	for name, err := range map[string]error{"exec": execErr, "query": queryErr, "row": rowErr, "record": recordErr, "kernel": kernelErr, "err": kept.Err()} {
		if !errors.Is(err, work.ErrUnitEnded) {
			t.Errorf("%s after the work: %v", name, err)
		}
	}
	cancelled, cancel := context.WithCancel(t.Context())
	_, err := w.begin(cancelled, false, func(ctx context.Context, u *work.Unit) error {
		cancel()
		_, aerr := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "late"})
		return aerr
	})
	if !errors.Is(err, work.ErrUnitEnded) {
		t.Errorf("a statement after the work's context ended: %v", err)
	}
	var zero work.Unit
	var none *work.Unit
	if _, zerr := notesdb.New(zero.Tx()).RenameNote(ctx, notesdb.RenameNoteParams{ID: uuid.New(), Body: "x"}); !errors.Is(zerr, work.ErrUnitEnded) || !errors.Is(none.Record(ctx, entry.Entry{}), work.ErrUnitEnded) || none.Organization() != uuid.Nil {
		t.Errorf("a unit no kernel path made: %v", zerr)
	}
}

// A unit records only the kinds of its own module, and a read-only unit records nothing.
func TestAUnitRecordsOnlyItsOwnKindsAndOnlyWhenItMayWrite(t *testing.T) {
	w := newWorld(t)
	_, err := w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		return u.Record(ctx, entry.Entry{Kind: "blob.object.linked", Target: entry.Ref{Kind: "blob.object", ID: uuid.New()}})
	})
	if !errors.Is(err, work.ErrNotYourKind) {
		t.Errorf("another part's kind: %v", err)
	}
	_, err = w.begin(t.Context(), true, func(ctx context.Context, u *work.Unit) error {
		return u.Record(ctx, entry.Entry{Kind: example.KindNoteAdded, Target: entry.Ref{Kind: "example.note", ID: uuid.New()}})
	})
	if !errors.Is(err, work.ErrReadOnly) {
		t.Errorf("a read-only unit: %v", err)
	}
}

// Begin refuses a start without what a unit needs, an end check that was not read from the catalogue (the zero Checker knows no
// table and would pass everything), and a transaction not bound with the options of a unit, which the database would not check at
// its commit.
func TestBeginRefusesAStartWithoutWhatAUnitNeeds(t *testing.T) {
	w := newWorld(t)
	for name, opts := range map[string]tenancy.Options{"the kernel's own": {}, "read-only": {ReadOnly: true}} {
		err := tenancy.InOrg(t.Context(), w.a, opts, func(ctx context.Context, tx tenancy.Tx) error {
			_, _, _, berr := work.Begin(ctx, work.Start{Scope: w.a, Tx: tx, Module: example.Name, ReadOnly: opts.ReadOnly, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())})
			return berr
		})
		if !errors.Is(err, work.ErrBadStart) {
			t.Errorf("a unit begun on a transaction bound as %s: %v", name, err)
		}
	}
	err := w.rec.InOrg(t.Context(), w.a, w.checker.Unit(tenancy.Options{}), func(_ context.Context, other tenancy.Tx) error {
		_, _, _, berr := work.Begin(t.Context(), work.Start{Scope: w.a, Tx: other, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())})
		if !errors.Is(berr, work.ErrBadStart) {
			t.Errorf("a unit begun with a context that is not its transaction's: %v", berr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = tenancy.InOrg(t.Context(), w.a, w.checker.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
		good := work.Start{Scope: w.a, Tx: tx, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())}
		for name, s := range map[string]work.Start{
			"no transaction": {Scope: w.a, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())},
			"no scope":       {Tx: tx, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())},
			"no module":      {Scope: w.a, Tx: tx, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())},
			"no clock":       {Scope: w.a, Tx: tx, Module: example.Name, Recorder: w.rec, Checker: w.checker},
			"no recorder":    {Scope: w.a, Tx: tx, Module: example.Name, Checker: w.checker, Clock: clock.NewFake(time.Now())},
			"no checker":     {Scope: w.a, Tx: tx, Module: example.Name, Recorder: w.rec, Clock: clock.NewFake(time.Now())},
			"a zero checker": {Scope: w.a, Tx: tx, Module: example.Name, Recorder: w.rec, Checker: &work.Checker{}, Clock: clock.NewFake(time.Now())},
		} {
			if _, _, _, berr := work.Begin(ctx, s); !errors.Is(berr, work.ErrBadStart) {
				t.Errorf("%s: %v", name, berr)
			}
		}
		_, _, end, berr := work.Begin(ctx, good)
		end.Close()
		return berr
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The end check is read from the catalogue: every table behind the wall that is not bookkeeping is checked, each partition as its
// table; a declaration of bookkeeping must name a table behind the wall, once, with a reason.
func TestTheCheckerKnowsTheWalledTablesAndRefusesBadBookkeeping(t *testing.T) {
	w := newWorld(t)
	tables := w.checker.Tables()
	for _, want := range []string{"example.notes", "example.tags", "kernel.blob_objects", "kernel.organization_limits", "kernel.record_entries", "kernel.org_keys"} {
		if !slices.Contains(tables, want) {
			t.Errorf("%s is not checked: %v", want, tables)
		}
	}
	for _, kept := range []string{"example.reads", "example.tags_0", "kernel.jobs", "kernel.idempotency_keys", "kernel.record_entries_2027_01"} {
		if slices.Contains(tables, kept) {
			t.Errorf("%s is checked", kept)
		}
	}
	for name, kept := range map[string][]work.Bookkeeping{
		"a table not behind the wall": {{Table: "kernel.organizations", Reason: "x"}},
		"a table that is not there":   {{Table: "example.nope", Reason: "x"}},
		"a table twice":               {reads, reads},
		"no reason":                   {{Table: "example.reads"}},
		"no schema":                   {{Table: "reads", Reason: "x"}},
	} {
		if _, err := wall.NewChecker(t.Context(), w.cell, kept); !errors.Is(err, work.ErrBookkeeping) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The kernel's own bookkeeping is these tables and no other: a change to the list is a design decision.
func TestTheKernelsBookkeepingIsExactlyThese(t *testing.T) {
	var got []string
	for _, b := range work.KernelBookkeeping() {
		got = append(got, b.Table)
	}
	want := []string{"kernel.jobs", "kernel.idempotency_keys", "kernel.resource_days", "kernel.resource_reports", "kernel.resource_work", "kernel.station_items", "kernel.station_claim_assertions", "kernel.station_objects", "kernel.station_seen"}
	if !slices.Equal(got, want) {
		t.Errorf("the kernel's bookkeeping is %v, want %v", got, want)
	}
}
