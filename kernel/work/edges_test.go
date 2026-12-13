package work_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// silently runs fn in a unit that records nothing, after a note with a tag was added in a unit of its own, and returns what the
// end of the unit said.
func (w *world) silently(t *testing.T, fn func(ctx context.Context, q *notesdb.Queries, org, note uuid.UUID) error) (bool, error) {
	t.Helper()
	var note example.Note
	if _, err := w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) (err error) {
		if note, err = example.Add(ctx, u, "kept"); err == nil {
			err = example.Tag(ctx, u, note.ID, "red")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		return fn(ctx, notesdb.New(u.Tx()), u.Organization(), note.ID)
	})
}

func unrecordedTables(err error) []string {
	var unrecorded *work.UnrecordedError
	if errors.As(err, &unrecorded) {
		return unrecorded.Tables
	}
	return nil
}

// The end check sees what the database wrote for the statement as well as what the statement named: a delete of a note that
// cascades to its tags names both tables, and a tag, whose row is in a partition of example.tags, is named by its table.
func TestTheEndCheckSeesCascadesAndPartitions(t *testing.T) {
	w := newWorld(t)
	_, err := w.silently(t, func(ctx context.Context, q *notesdb.Queries, org, note uuid.UUID) error {
		_, derr := q.DeleteNote(ctx, notesdb.DeleteNoteParams{OrgID: org, ID: note})
		return derr
	})
	if got := unrecordedTables(err); !slices.Equal(got, []string{"example.notes", "example.tags"}) {
		t.Errorf("a delete that cascades: %v, %v", got, err)
	}
	_, err = w.silently(t, func(ctx context.Context, q *notesdb.Queries, org, note uuid.UUID) error {
		_, aerr := q.AddTag(ctx, notesdb.AddTagParams{OrgID: org, ID: uuid.New(), NoteID: note, Tag: "blue"})
		return aerr
	})
	if got := unrecordedTables(err); !slices.Equal(got, []string{"example.tags"}) {
		t.Errorf("a row of a partition: %v, %v", got, err)
	}
}

// The mark is of statements that wrote a row: an update that matched a row and changed no value is a write the unit did not
// record, and is refused; an update that matched no row wrote nothing, and passes as no change.
func TestTheEndCheckSeesEveryStatementThatWroteARow(t *testing.T) {
	w := newWorld(t)
	_, err := w.silently(t, func(ctx context.Context, q *notesdb.Queries, org, note uuid.UUID) error {
		_, rerr := q.RenameNote(ctx, notesdb.RenameNoteParams{OrgID: org, ID: note, Body: "kept"})
		return rerr
	})
	if got := unrecordedTables(err); !slices.Equal(got, []string{"example.notes"}) {
		t.Errorf("an update that changed no value: %v, %v", got, err)
	}
	changed, err := w.silently(t, func(ctx context.Context, q *notesdb.Queries, org, _ uuid.UUID) error {
		_, rerr := q.RenameNote(ctx, notesdb.RenameNoteParams{OrgID: org, ID: uuid.New(), Body: "x"})
		return rerr
	})
	if err != nil || changed {
		t.Errorf("an update of no row: changed %v, %v", changed, err)
	}
}

// A unit of any module is checked on every table behind the wall, its own module's or not: a write of another module's table,
// which the migration check refuses when the module is built, is refused at the end of the unit too.
func TestAUnitIsCheckedOnEveryTableBehindTheWall(t *testing.T) {
	w := newWorld(t)
	add := func(ctx context.Context, u *work.Unit) error {
		_, err := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "unrecorded"})
		return err
	}
	for _, module := range []string{example.Name, "other"} {
		if _, err := w.beginFor(t.Context(), module, false, add); !slices.Equal(unrecordedTables(err), []string{"example.notes"}) {
			t.Errorf("a write of example.notes by a unit of %s: %v", module, err)
		}
	}
}

// The checker does not start on a database whose marks, check at commit or wall are not what kernel.wall and the kernel's migration
// made, and names what differs: a table walled by hand with none, a mark that names the wrong root or fires on the wrong event, a
// check at commit that is never queued, a partition left unwalled under a walled table, a function of the check replaced in place
// or made to look its calls up in another schema first, a trigger of its own on a table behind the wall that says a check is
// queued or an entry was recorded, a second policy that lets every row through, and a guard of the kernel turned off.
func TestTheCheckerRefusesATableBehindTheWallWithoutItsMark(t *testing.T) {
	for dir, differs := range map[string]string{
		"unmarked": "unmarked.things", "wrongroot": "wrongroot.things", "wrongevent": "wrongevent.things", "neverqueued": "neverqueued.things",
		"unwalledpartition": "unwalledpartition.events_2026",
		"replacedcheck":     "kernel.unit_commit", "searchpath": "kernel.unit_commit", "extratrigger": "the triggers outside the wall",
		"recordforged": "the triggers outside the wall", "extrapolicy": "the policies", "guardoff": "a trigger turned off",
	} {
		cell := wall.NewCell(t, wall.SourceOf(dir, wall.Migrations{FS: os.DirFS("testdata/" + dir)}))
		_, err := worktest.NewChecker(t.Context(), cell, nil)
		var refused *work.NotMarkedError
		if !errors.As(err, &refused) || !errors.Is(err, work.ErrNotMarked) || !slices.Contains(refused.Differs, differs) {
			t.Errorf("%s: %v", dir, err)
		}
	}
}

// Only the unit's own entries spare it the full check: an entry written in the unit's transaction from the context of an
// earlier unit on the same connection does not count for this one, and a second unit cannot be begun in a unit's transaction.
func TestOnlyTheUnitsOwnEntriesSpareItTheCheck(t *testing.T) {
	w := newWorld(t)
	var kept context.Context
	if _, err := w.begin(actortest.Job(t.Context(), "example.tidy", uuid.New()), false, func(ctx context.Context, u *work.Unit) error {
		kctx, _, err := work.KernelOf(ctx, u)
		kept = kctx
		return err
	}); err != nil {
		t.Fatal(err)
	}
	_, err := w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		if _, aerr := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "silent"}); aerr != nil {
			return aerr
		}
		_, k, kerr := work.KernelOf(ctx, u)
		if kerr != nil {
			return kerr
		}
		return w.rec.Record(kept, k.Tx, k.Scope, entry.Entry{Kind: example.KindNoteAdded, Target: entry.Ref{Kind: "example.note", ID: uuid.New()}})
	})
	if !errors.Is(err, work.ErrUnrecorded) {
		t.Errorf("an entry of another unit's context: %v", err)
	}
	_, err = w.begin(t.Context(), false, func(ctx context.Context, u *work.Unit) error {
		_, k, kerr := work.KernelOf(ctx, u)
		if kerr != nil {
			return kerr
		}
		_, _, _, berr := work.Begin(ctx, work.Start{Scope: k.Scope, Tx: k.Tx, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())})
		return berr
	})
	if !errors.Is(err, work.ErrBadStart) {
		t.Errorf("a second unit in a unit's transaction: %v", err)
	}
}

// Every table of the kernel behind the wall is checked unless it is on the kernel's list of bookkeeping: a new table of the
// kernel is checked the day its migration runs, and a unit that writes it without an entry is refused. The tables are read
// from the tenancy part's own list of the catalogue, not from the checker's.
func TestEveryWalledTableOfTheKernelIsCheckedOrKept(t *testing.T) {
	w := newWorld(t)
	tables, err := w.cell.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, b := range work.KernelBookkeeping() {
		kept = append(kept, b.Table)
	}
	checked, walled := w.checker.Tables(), 0
	for _, tb := range tables {
		name := tb.Schema + "." + tb.Name
		if tb.Schema != "kernel" || !tb.Walled {
			continue
		}
		walled++
		if !slices.Contains(checked, name) && !slices.Contains(kept, name) {
			t.Errorf("%s is behind the wall, not checked and not kept", name)
		}
	}
	if walled < len(kept) {
		t.Errorf("%d tables of the kernel behind the wall", walled)
	}
}

// What gets past the end check does not commit: the database checks the transaction at its commit. A write after the end check,
// through the raw handle the kernel's own code holds, and a write whose end check was skipped (as a unit made to say it is
// read-only once had it skipped) are refused at the COMMIT, with the end check's own error, and the rows are not there.
func TestAWriteThatGetsPastTheEndCheckDoesNotCommit(t *testing.T) {
	w := newWorld(t)
	for name, late := range map[string]bool{"a write after the end check": true, "a write whose end check was skipped": false} {
		err := work.AtCommit(w.rec.InOrg(t.Context(), w.a, w.checker.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
			uctx, u, end, berr := work.Begin(actortest.Job(ctx, "example.tidy", uuid.New()), work.Start{Scope: w.a, Tx: tx, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())})
			if berr != nil {
				return berr
			}
			add := notesdb.AddNoteParams{OrgID: w.a.Organization().ID(), ID: uuid.New(), Body: "past the check"}
			if !late {
				if _, aerr := notesdb.New(u.Tx()).AddNote(uctx, add); aerr != nil {
					return aerr
				}
				work.SkipCheck(end)
			}
			end.Close()
			if _, cerr := end.Check(ctx); cerr != nil {
				return cerr
			}
			if late {
				_, aerr := notesdb.New(tx).AddNote(ctx, add)
				return aerr
			}
			return nil
		}))
		var unrecorded *work.UnrecordedError
		if !errors.As(err, &unrecorded) || !slices.Equal(unrecorded.Tables, []string{"example.notes"}) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := w.notes(t); len(got) != 0 {
		t.Errorf("a write past the end check committed: %+v", got)
	}
}
