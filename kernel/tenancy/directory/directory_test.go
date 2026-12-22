package directory_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// Every transaction of the directory's door lasts at most five seconds (the database ends a longer one), so the readers of the
// access feed can rely on that bound; bookkeeping is marked as such, and a recorded write is not.
func TestEveryTransactionOfTheDoorIsHeldToItsLongestDuration(t *testing.T) {
	cell := wall.NewCell(t)
	door := directory.New(cell)
	ctx := t.Context()
	check := func(name, housekeep string) func(ctx context.Context, tx data.DBTX) error {
		return func(ctx context.Context, tx data.DBTX) error {
			q := fixturedb.New(tx)
			v, err := q.Setting(ctx, "transaction_timeout")
			if err != nil {
				return err
			}
			if v != "5s" {
				t.Errorf("%s: transaction_timeout is %s", name, v)
			}
			if housekeep == "" {
				return nil
			}
			h, err := q.Setting(ctx, "launchway.housekeep")
			if err != nil || h != housekeep {
				t.Errorf("%s: the mark of housekeeping is %q (%v), want %q", name, h, err, housekeep)
			}
			return err
		}
	}
	if err := door.Read(ctx, check("read", "")); err != nil {
		t.Fatal(err)
	}
	if err := door.Touch(ctx, check("touch", "on")); err != nil {
		t.Fatal(err)
	}
	if err := door.Write(ctx, func(ctx context.Context, tx data.DBTX) ([]directory.Entry, error) {
		return []directory.Entry{{Kind: "access.test.done"}}, check("write", "")(ctx, tx)
	}); err != nil {
		t.Fatal(err)
	}
	if directory.MaxDuration.String() != "5s" {
		t.Errorf("the longest duration is %s", directory.MaxDuration)
	}
}

// A write records what fn returns in the installation's trail, with the operator it names as the actor (the system when it names
// none), and a write that would record nothing is refused and changes nothing.
func TestAWriteRecordsItsEntriesAndIsRefusedWithoutOne(t *testing.T) {
	cell := wall.NewCell(t)
	door := directory.New(cell)
	ctx := t.Context()
	op := uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a75")
	if err := door.Write(ctx, func(context.Context, data.DBTX) ([]directory.Entry, error) {
		return []directory.Entry{{Kind: "access.test.by_host", Facts: map[string]any{"purpose": "first_operator"}}, {Kind: "access.test.by_operator", Operator: op}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	for name, entries := range map[string][]directory.Entry{"no entry": nil, "an entry of no kind": {{Kind: ""}}} {
		if err := door.Write(ctx, func(context.Context, data.DBTX) ([]directory.Entry, error) { return entries, nil }); !errors.Is(err, directory.ErrNoEntry) {
			t.Errorf("%s: %v", name, err)
		}
	}
	trail, err := cell.Trail(ctx, uuid.Nil, 100)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range trail {
		got = append(got, e.Kind+" "+e.ActorKind+" "+e.OperatorRef.String())
	}
	want := []string{"access.test.by_host system " + uuid.Nil.String(), "access.test.by_operator operator " + op.String()}
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("the trail: %v", got)
	}
}

// A door inside a door is refused: the inner call would open a second transaction while the first holds its connection.
func TestTheDoorIsNotOpenedInsideItself(t *testing.T) {
	cell := wall.NewCell(t)
	door := directory.New(cell)
	err := door.Touch(t.Context(), func(ctx context.Context, _ data.DBTX) error {
		return door.Read(ctx, func(context.Context, data.DBTX) error { return nil })
	})
	if !errors.Is(err, tenancy.ErrNested) {
		t.Errorf("a door inside the door: %v", err)
	}
}

// An Organization's transaction of the door is bound to that Organization and held to the same longest duration; it serves an active or a suspended Organization, for reading and for writing, and refuses one being deleted, one
// that does not exist, and the nil id.
func TestAnOrganizationsTransactionServesItWhileActiveOrSuspendedAndNoLonger(t *testing.T) {
	cell := wall.NewCell(t)
	door := directory.New(cell)
	ctx := t.Context()
	scope := wall.NewOrganization(t, cell, "door-org")
	org := scope.Organization().ID()
	check := func(readOnly bool) error {
		return door.Org(ctx, org, readOnly, func(ctx context.Context, tx data.DBTX, got tenancy.Scope) error {
			q := fixturedb.New(tx)
			v, err := q.Setting(ctx, "transaction_timeout")
			if err != nil || v != "5s" {
				t.Errorf("transaction_timeout is %s (%v)", v, err)
			}
			bound, err := data.BoundOrganization(ctx, tx)
			if err != nil || bound != org.String() || got.Organization().ID() != org {
				t.Errorf("bound to %s, scope %s (%v), want %s", bound, got.Organization().ID(), err, org)
			}
			return nil
		})
	}
	both := func(state string, want error) {
		for _, readOnly := range []bool{true, false} {
			if err := check(readOnly); !errors.Is(err, want) {
				t.Fatalf("%s, read-only %v: %v, want %v", state, readOnly, err, want)
			}
		}
	}
	both("active", nil)
	if _, err := cell.Suspend(ctx, org); err != nil {
		t.Fatal(err)
	}
	both("suspended", nil)
	if _, err := cell.BeginDeletion(ctx, org); err != nil {
		t.Fatal(err)
	}
	both("being deleted", tenancy.ErrGone)
	missing, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	if err = checkOne(ctx, door, missing); !errors.Is(err, tenancy.ErrNotFound) {
		t.Errorf("an Organization that does not exist: %v", err)
	}
	if err = checkOne(ctx, door, uuid.Nil); !errors.Is(err, tenancy.ErrNoScope) {
		t.Errorf("the nil id: %v", err)
	}
}

func checkOne(ctx context.Context, door *directory.Door, org uuid.UUID) error {
	return door.Org(ctx, org, true, func(context.Context, data.DBTX, tenancy.Scope) error { return nil })
}

// deadlock has two transactions of the door rename two widgets in opposite orders, each holding its first when it asks for the other's, so
// that the database ends one of them. It returns how many times the two ran, and what each came to.
func deadlock(t *testing.T, how ...directory.OrgOption) (runs int64, first, second error) {
	t.Helper()
	cell := wall.NewCell(t, fixture.Source())
	door := directory.New(cell)
	org := wall.NewOrganization(t, cell, "door-org").Organization().ID()
	widgets := [2]uuid.UUID{uuid.New(), uuid.New()}
	if err := door.Org(t.Context(), org, false, func(ctx context.Context, tx data.DBTX, _ tenancy.Scope) error {
		for i, name := range []string{"left", "right"} {
			if _, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org, ID: widgets[i], Name: name}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	var count atomic.Int64
	holds := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
	rename := func(me int) func(context.Context) error {
		return func(ctx context.Context) error {
			mine := 0
			return door.Org(ctx, org, false, func(ctx context.Context, tx data.DBTX, _ tenancy.Scope) error {
				count.Add(1)
				mine++
				for i, w := range []int{me, 1 - me} {
					was, err := fixturedb.New(tx).GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: org, ID: widgets[w]})
					if err != nil {
						return err
					}
					if _, err = fixturedb.New(tx).RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: org, ID: widgets[w], Name: was.Name + "+"}); err != nil {
						return err
					}
					if i == 0 && mine == 1 {
						close(holds[me])
						select {
						case <-holds[1-me]:
						case <-ctx.Done():
							return ctx.Err()
						}
					}
				}
				return nil
			}, how...)
		}
	}
	one, two := spawn.Go(t.Context(), "left first", rename(0)), spawn.Go(t.Context(), "right first", rename(1))
	first, second = one.Wait(t.Context()), two.Wait(t.Context())
	return count.Load(), first, second
}

// A transaction the database ended for a deadlock is run again only for a caller that said it is safe to; any other is told, and what it did
// is undone.
func TestADeadlockIsRunAgainOnlyWhenTheCallerSaidItIsSafe(t *testing.T) {
	runs, first, second := deadlock(t)
	if runs != 2 || (first == nil) == (second == nil) || !errors.Is(errors.Join(first, second), data.ErrConflict) {
		t.Errorf("nothing was said: %d runs, %v and %v; want one of the two refused as a conflict", runs, first, second)
	}
	if runs, first, second = deadlock(t, directory.RunAgain(1)); runs != 3 || first != nil || second != nil {
		t.Errorf("it is safe to run again: %d runs, %v and %v; want three runs and both done", runs, first, second)
	}
}

// An error that another run would not mend is the caller's at once, however often it may be run.
func TestAnErrorOfTheFunctionIsNotRunAgainAndUndoesWhatItDid(t *testing.T) {
	cell := wall.NewCell(t, fixture.Source())
	door := directory.New(cell)
	org := wall.NewOrganization(t, cell, "door-org").Organization().ID()
	id, no, runs := uuid.New(), errors.New("no"), 0
	err := door.Org(t.Context(), org, false, func(ctx context.Context, tx data.DBTX, _ tenancy.Scope) error {
		runs++
		if _, err := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: org, ID: id, Name: "w"}); err != nil {
			return err
		}
		return no
	}, directory.RunAgain(3))
	if !errors.Is(err, no) || runs != 1 {
		t.Errorf("%d runs, %v", runs, err)
	}
	if err = door.Org(t.Context(), org, true, func(ctx context.Context, tx data.DBTX, _ tenancy.Scope) error {
		_, gerr := fixturedb.New(tx).GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: org, ID: id})
		return gerr
	}); !tenancy.IsNoRows(err) {
		t.Errorf("what it wrote before it failed: %v", err)
	}
}

// The trail is read a page at a time, oldest first, each page after the last entry of the one before; a page holds at least one.
func TestTheTrailIsReadInPagesOldestFirst(t *testing.T) {
	door := directory.New(wall.NewCell(t))
	ctx := t.Context()
	kinds := []string{"access.test.one", "access.test.two", "access.test.three"}
	for _, k := range kinds {
		if err := door.Write(ctx, func(context.Context, data.DBTX) ([]directory.Entry, error) {
			return []directory.Entry{{Kind: k, Facts: map[string]any{"count": int64(1)}}}, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, size := range []int32{-1, 0, 1, 2, 100} {
		var got []string
		after, pages := uuid.Nil, 0
		for {
			page, err := door.Trail(ctx, after, size)
			if err != nil {
				t.Fatal(err)
			}
			if len(page) == 0 {
				break
			}
			if len(page) > max(int(size), 1) {
				t.Fatalf("a page of %d holds %d", size, len(page))
			}
			for _, e := range page {
				got = append(got, e.Kind)
			}
			after = page[len(page)-1].ID
			pages++
		}
		if want := (len(kinds) + max(int(size), 1) - 1) / max(int(size), 1); pages != want || len(got) != 3 || got[0] != kinds[0] || got[1] != kinds[1] || got[2] != kinds[2] {
			t.Errorf("pages of %d: %v in %d pages, want %d", size, got, pages, want)
		}
	}
}
