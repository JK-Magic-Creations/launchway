package door_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func caller(request string) door.Caller {
	return door.Caller{
		Actor: entry.Actor{Kind: entry.ActorPerson, Ref: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), Via: entry.ViaToken},
		Call:  entry.Call{Operation: "makeThing", Method: "POST", Request: request},
	}
}

// madeKind is the kind of entry the work of these tests records when it changes something.
const madeKind entry.Kind = "example.thing_made"

func newRecorder(t *testing.T) *recordtest.MemoryRecorder {
	t.Helper()
	rec := recordtest.Memory()
	if err := rec.Registry().Declare("example", entry.Spec{Kind: madeKind, Explain: "A thing was made."}); err != nil {
		t.Fatal(err)
	}
	return rec
}

func calls(rows []entry.Row) []entry.Row {
	var out []entry.Row
	for _, r := range rows {
		if r.Kind == entry.CallKind {
			out = append(out, r)
		}
	}
	return out
}

// The door hands the work the unit of work of its module, and ends a call that can change something with one entry when the end
// of the unit found a change (an entry of the work, or a row of bookkeeping), in its transaction: not for a read, not for work that changed nothing, not for work no request
// asked for, not for a replay, and not when the work fails (the whole transaction is gone). No handler says whether it changed
// anything. The entry names the caller and the call the door put in the context.
// orgCase is one piece of work given to door.Org, and the number of call entries it must leave.
type orgCase struct {
	name       string
	readOnly   bool
	withCaller bool
	change     bool
	keep       bool
	replayed   bool
	err        error
	want       int
}

// work does what the case says: a write of bookkeeping, an entry, and the answer.
func (c orgCase) work(ctx context.Context, u *work.Unit) (bool, error) {
	if c.keep {
		if err := notesdb.New(u.Tx()).CountRead(ctx, notesdb.CountReadParams{OrgID: u.Organization(), ID: uuid.New()}); err != nil {
			return false, err
		}
	}
	if c.change {
		if err := u.Record(ctx, entry.Entry{Kind: madeKind, Target: entry.Ref{Kind: "example.thing", ID: uuid.New()}}); err != nil {
			return false, err
		}
	}
	return c.replayed, c.err
}

func TestOrgEndsTheCallInItsTransactionAndOnlyThen(t *testing.T) {
	cell := wall.NewCell(t, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	unit := door.Unit{Module: "example", Checker: wall.Checker(t, cell, work.Bookkeeping{Table: "example.reads", Reason: "a count"}), Clock: clock.NewFake(time.Now())}
	boom := errors.New("the work failed")
	cases := []orgCase{
		{"a change", false, true, true, false, false, nil, 1},
		{"a change of bookkeeping alone", false, true, false, true, false, nil, 1},
		{"a read", true, true, false, false, false, nil, 0},
		{"work that changed nothing", false, true, false, false, false, nil, 0},
		{"work of the server's own", false, false, true, false, false, nil, 0},
		{"a replay", false, true, false, false, true, nil, 0},
		{"work that failed", false, true, true, false, false, boom, 0},
	}
	for i, c := range cases {
		rec := newRecorder(t)
		request := uuid.NewSHA1(uuid.NameSpaceURL, []byte{byte(i)}).String()
		var who *door.Caller
		if c.withCaller {
			cl := caller(request)
			who = &cl
		}
		var seen entry.Actor
		var module string
		ctx := t.Context()
		if !c.withCaller {
			ctx = actortest.Job(ctx, "example.tidy", uuid.New()) // the server's own work runs as the system
		}
		err := door.Org(ctx, scope, c.readOnly, rec, unit, who, func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
			seen, _ = entry.ActorFrom(ctx)
			module = u.Module()
			return c.work(ctx, u)
		})
		if !errors.Is(err, c.err) {
			t.Errorf("%s: %v", c.name, err)
		}
		got := calls(rec.Entries())
		if len(got) != c.want || module != "example" {
			t.Errorf("%s left %d call entries, want %d; the unit was of %q", c.name, len(got), c.want, module)
			continue
		}
		if c.withCaller && seen != caller(request).Actor {
			t.Errorf("%s: the work ran as %+v", c.name, seen)
		}
		if c.want == 1 && (got[0].Request != request || got[0].Operation != "makeThing" || got[0].Actor != caller(request).Actor || got[0].OrgID != scope.Organization().ID()) {
			t.Errorf("%s: the entry is %+v", c.name, got[0])
		}
	}
}

// A refused entry fails the work: the change and its entry stand or fall together.
func TestOrgFailsTheWorkWhenTheEntryIsRefused(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	unit := door.Unit{Module: "example", Checker: wall.Checker(t, cell), Clock: clock.NewFake(time.Now())}
	rec := newRecorder(t)
	full := errors.New("the ledger refuses")
	rec.FailWith(full)
	cl := caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
	change := func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
		return false, u.Record(ctx, entry.Entry{Kind: madeKind, Target: entry.Ref{Kind: "example.thing", ID: uuid.New()}})
	}
	err := door.Org(t.Context(), scope, false, rec, unit, &cl, change)
	if !errors.Is(err, full) {
		t.Errorf("the work went on without its entry: %v", err)
	}
	if err = door.Org(t.Context(), scope, false, nil, unit, &cl, change); !errors.Is(err, door.ErrNoRecorder) {
		t.Errorf("a change with no recorder: %v", err)
	}
}

// Record writes one entry in a transaction of its own, in the caller's name.
func TestRecordWritesOneEntryInTheCallersName(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	rec := recordtest.Memory()
	if err := rec.Registry().Declare("api", entry.Spec{Kind: "api.denied", Explain: "A caller was refused."}); err != nil {
		t.Fatal(err)
	}
	cl := caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
	org := scope.Organization().ID()
	if err := door.Record(t.Context(), scope, rec, cl, entry.Entry{Kind: "api.denied", Target: entry.TargetOfCall(org), Outcome: entry.Denied}); err != nil {
		t.Fatal(err)
	}
	got := rec.Entries()
	if len(got) != 1 || got[0].Outcome != entry.Denied || got[0].Actor != cl.Actor || got[0].Request != cl.Call.Request || got[0].OrgID != org {
		t.Errorf("the entries: %+v", got)
	}
}

// doors is a recorder that counts the doors a read was opened through: the ordinary door of the Organization, and the narrow mode
// that may write while it is suspended.
type doors struct {
	*recordtest.MemoryRecorder
	ordinary, narrow int
}

func (d *doors) InOrg(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	d.ordinary++
	return d.MemoryRecorder.InOrg(ctx, scope, opts, fn)
}

func (d *doors) Around(ctx context.Context, open func(ctx context.Context, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error, scope tenancy.Scope, opts tenancy.Options, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	d.narrow++
	return d.MemoryRecorder.Around(ctx, open, scope, opts, fn)
}

// A read of an active Organization runs through its ordinary door only; the narrow mode that may write while an Organization is
// suspended is used for a suspended one alone, after the ordinary door refused it and before anything ran; one being deleted is
// refused by both, and the read never runs.
func TestAReadUsesTheNarrowModeOnlyForASuspendedOrganization(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "acme")
	d := &doors{MemoryRecorder: recordtest.Memory()}
	runs := 0
	read := func() error {
		return door.Read(t.Context(), scope, d, caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a63"), func(context.Context, tenancy.Tx) error {
			runs++
			return nil
		})
	}
	if err := read(); err != nil || d.ordinary != 1 || d.narrow != 0 || runs != 1 {
		t.Fatalf("an active Organization's read: %v, ordinary %d, narrow %d, runs %d", err, d.ordinary, d.narrow, runs)
	}
	org := scope.Organization().ID()
	if _, err := cell.Suspend(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	if err := read(); err != nil || d.ordinary != 2 || d.narrow != 1 || runs != 2 {
		t.Fatalf("a suspended Organization's read: %v, ordinary %d, narrow %d, runs %d", err, d.ordinary, d.narrow, runs)
	}
	if _, err := cell.BeginDeletion(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	if err := read(); !errors.Is(err, tenancy.ErrGone) || runs != 2 {
		t.Errorf("a read of an Organization being deleted: %v, runs %d", err, runs)
	}
}

// readCase is one recorded read given to door.ReadUnit: what its handler does, whether the door then writes the read's entry, the
// error it must end with, and the number of entries it must leave.
type readCase struct {
	name             string
	note, keep, made bool
	fail             error
	record           bool
	want             error
	entries          int
}

// A recorded read runs as a unit of its module and commits with its entry: the entry is written after the handler, once the end
// of the unit found no change. A read that wrote a row behind the wall (one that needs an entry, or one of bookkeeping) or recorded
// an entry of its own is refused and leaves nothing, whether or not its entry would have been written; a read that fails leaves
// nothing; a read whose entry is not written (a windowed read past the first of its minute) commits with none.
func TestReadUnitCommitsARecordedReadOnlyWithItsEntryAndNoChange(t *testing.T) {
	cell := wall.NewCell(t, wall.SourceOf(example.Name, example.Migrations()))
	scope := wall.NewOrganization(t, cell, "acme")
	unit := door.Unit{Module: "example", Checker: wall.Checker(t, cell, work.Bookkeeping{Table: "example.reads", Reason: "a count"}), Clock: clock.NewFake(time.Now())}
	boom := errors.New("the read failed")
	for _, c := range []readCase{
		{name: "a read", record: true, entries: 1},
		{name: "a read counted in its window", entries: 0},
		{name: "a read that wrote a note", note: true, record: true, want: work.ErrUnrecorded},
		{name: "a counted read that wrote a note", note: true, want: work.ErrUnrecorded},
		{name: "a read that wrote its bookkeeping", keep: true, record: true, want: door.ErrReadChanged},
		{name: "a read that recorded an entry of its own", made: true, record: true, want: door.ErrReadChanged},
		{name: "a read that failed", fail: boom, record: true, want: boom},
	} {
		rec := newRecorder(t)
		err := door.ReadUnit(t.Context(), scope, rec, unit, caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a64"), func(ctx context.Context, u *work.Unit) error {
			if c.note {
				if _, err := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "slipped in"}); err != nil {
					return err
				}
			}
			if c.keep {
				if err := notesdb.New(u.Tx()).CountRead(ctx, notesdb.CountReadParams{OrgID: u.Organization(), ID: uuid.New()}); err != nil {
					return err
				}
			}
			if c.made {
				if err := u.Record(ctx, entry.Entry{Kind: madeKind, Target: entry.Ref{Kind: "example.thing", ID: uuid.New()}}); err != nil {
					return err
				}
			}
			return c.fail
		}, func(ctx context.Context, tx tenancy.Tx) error {
			if !c.record {
				return nil
			}
			return rec.Record(ctx, tx, scope, entry.Entry{Kind: madeKind, Target: entry.Ref{Kind: "example.thing", ID: uuid.New()}})
		})
		if !errors.Is(err, c.want) || (err == nil) != (c.want == nil) || len(rec.Entries()) != c.entries {
			t.Errorf("%s: %v, %d entries", c.name, err, len(rec.Entries()))
		}
	}
	if err := door.ReadUnit(t.Context(), scope, nil, unit, caller("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a65"), nil, nil); !errors.Is(err, door.ErrNoRecorder) {
		t.Errorf("a read with no recorder: %v", err)
	}
}
