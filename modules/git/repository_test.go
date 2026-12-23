package git_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// world is a cell with the module's tables, two Organizations, and units of work of the module.
type world struct {
	h     *git.Hosting
	queue *fakeQueue
	url   string
	cell  *wall.Cell
	a, b  tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units worktest.Units
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return newWorldOf(t, git.Config{})
}

// newWorldOf is a world whose Git was told what c says.
func newWorldOf(t *testing.T, c git.Config) *world {
	t.Helper()
	man := git.Module{}.Manifest()
	cell, url := wall.NewCellAt(t, wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	h, queue := onDisk(t, c)
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(man.Name, man.Records...); err != nil {
		t.Fatal(err)
	}
	return &world{
		h: h, queue: queue, url: url, cell: cell, a: wall.NewOrganization(t, cell, "git-a"), b: wall.NewOrganization(t, cell, "git-b"), rec: rec,
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)},
	}
}

// do runs fn in a unit of the module for the Organization of scope, in the name of a person.
func (w *world) do(t *testing.T, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	ctx := actortest.User(t.Context(), uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), uuid.New())
	return w.units.Do(ctx, scope, readOnly, fn)
}

func (w *world) create(t *testing.T, scope tenancy.Scope, in git.NewRepository) (git.Repository, error) {
	t.Helper()
	var r git.Repository
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		r, err = w.h.Create(ctx, u, in)
		return err
	})
	return r, err
}

func (w *world) mustCreate(t *testing.T, scope tenancy.Scope, name string) git.Repository {
	t.Helper()
	r, err := w.create(t, scope, git.NewRepository{Name: name})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return r
}

func (w *world) mustChange(t *testing.T, scope tenancy.Scope, r git.Repository, c git.Change) git.Repository {
	t.Helper()
	r, err := w.change(t, scope, r, c)
	if err != nil {
		t.Fatalf("change %s: %v", r.Name, err)
	}
	return r
}

func (w *world) mustTrash(t *testing.T, scope tenancy.Scope, r git.Repository) git.Repository {
	t.Helper()
	r, err := w.trash(t, scope, r)
	if err != nil || r.TrashedAt == nil {
		t.Fatalf("trash %s: %+v %v", r.Name, r, err)
	}
	return r
}

func (w *world) find(t *testing.T, scope tenancy.Scope, name string) (git.Repository, bool, error) {
	t.Helper()
	var (
		r     git.Repository
		moved bool
	)
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		r, moved, err = w.h.Find(ctx, u, name)
		return err
	})
	return r, moved, err
}

func (w *world) change(t *testing.T, scope tenancy.Scope, r git.Repository, c git.Change) (git.Repository, error) {
	t.Helper()
	return w.write(t, scope, func(ctx context.Context, u *work.Unit) (git.Repository, error) {
		return w.h.Update(ctx, u, r.ID, r.Version, c)
	})
}

// write runs one change of a repository in a write unit of the Organization.
func (w *world) write(t *testing.T, scope tenancy.Scope, f func(context.Context, *work.Unit) (git.Repository, error)) (git.Repository, error) {
	t.Helper()
	var out git.Repository
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = f(ctx, u)
		return err
	})
	return out, err
}

func (w *world) setVisibility(t *testing.T, scope tenancy.Scope, r git.Repository, v git.Visibility) (git.Repository, error) {
	t.Helper()
	return w.write(t, scope, func(ctx context.Context, u *work.Unit) (git.Repository, error) {
		return w.h.SetVisibility(ctx, u, r.ID, r.Version, v)
	})
}

func (w *world) trash(t *testing.T, scope tenancy.Scope, r git.Repository) (git.Repository, error) {
	t.Helper()
	var out git.Repository
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.h.Trash(ctx, u, r.ID, r.Version)
		return err
	})
	return out, err
}

// restore restores the repository r of the trash at the version read.
func (w *world) restore(t *testing.T, scope tenancy.Scope, r git.Repository, name string) (git.Repository, error) {
	t.Helper()
	var out git.Repository
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.h.Restore(ctx, u, r.ID, r.Version, name)
		return err
	})
	return out, err
}

// purge purges the repository r of the trash at the version read.
func (w *world) purge(t *testing.T, scope tenancy.Scope, r git.Repository, confirm string) error {
	t.Helper()
	return w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.Purge(ctx, u, r.ID, r.Version, confirm)
		return err
	})
}

// kinds are the kinds of the entries recorded so far, in order.
func (w *world) kinds() []entry.Kind {
	var out []entry.Kind
	for _, r := range w.rec.Entries() {
		out = append(out, r.Kind)
	}
	return out
}

// facts are the facts of the last entry recorded.
func (w *world) facts(t *testing.T) map[string]any {
	t.Helper()
	rows := w.rec.Entries()
	if len(rows) == 0 {
		t.Fatal("nothing recorded")
	}
	out := map[string]any{}
	if err := json.Unmarshal(rows[len(rows)-1].Facts, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func ptr[T any](v T) *T { return &v }

func TestARepositoryIsCreatedWithSafeDefaultsAndFoundByItsNameInAnyCase(t *testing.T) {
	w := newWorld(t)
	r := w.mustCreate(t, w.a, "Payments")
	if r.Name != "Payments" || r.Visibility != git.Private || r.DefaultBranch != "main" || r.Archived || r.Version != 1 {
		t.Errorf("created: %+v", r)
	}
	for _, name := range []string{"Payments", "payments", "PAYMENTS"} {
		got, moved, err := w.find(t, w.a, name)
		if err != nil || moved || got.ID != r.ID {
			t.Errorf("find %s: %+v moved=%v %v", name, got, moved, err)
		}
	}
	if !slices.Equal(w.kinds(), []entry.Kind{git.KindServerRegistered, git.KindRefRuleCreated, git.KindCreated}) {
		t.Errorf("entries %v", w.kinds())
	}
	if f := w.facts(t); f["name"] != "Payments" || f["visibility"] != "private" || f["default_branch"] != "main" {
		t.Errorf("facts %v", f)
	}
	if rows := w.rec.Entries(); rows[2].Target != (entry.Ref{Kind: git.TargetRepository, ID: r.ID}) {
		t.Errorf("target %+v", rows[1].Target)
	}
}

func TestANameIsHeldByOneLiveRepositoryOfAnOrganizationWhateverItsCase(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "shop")
	if _, err := w.create(t, w.a, git.NewRepository{Name: "SHOP"}); !errors.Is(err, git.ErrTaken) {
		t.Errorf("a second repository of the name: %v", err)
	}
	if _, err := w.create(t, w.b, git.NewRepository{Name: "shop"}); err != nil {
		t.Errorf("another Organization may use the name: %v", err)
	}
	// Each Organization's first repository makes its default Git server.
	if len(w.rec.Entries()) != 6 {
		t.Errorf("entries %v", w.kinds())
	}
}

func TestACreationWithABadNameBranchOrVisibilityWritesNothing(t *testing.T) {
	w := newWorld(t)
	for _, in := range []git.NewRepository{
		{Name: "a/b"}, {Name: "x.git"}, {Name: "settings"},
		{Name: "ok", DefaultBranch: "a..b"}, {Name: "ok", DefaultBranch: "refs/heads/main"},
		{Name: "ok", Visibility: "secret"}, {Name: "ok", Visibility: git.Public}, {Name: "ok", Visibility: git.Internal},
	} {
		if _, err := w.create(t, w.a, in); !errors.Is(err, git.ErrInvalid) {
			t.Errorf("%+v: %v", in, err)
		}
	}
	if _, _, err := w.find(t, w.a, "ok"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a refused creation left a repository: %v", err)
	}
	if len(w.rec.Entries()) != 0 {
		t.Errorf("entries %v", w.kinds())
	}
}

// The old address keeps leading to the repository, and is reserved: no other repository takes it, by creation, rename or
// restore, while it leads there, so the address cannot be taken over to receive what was meant for the renamed repository.
func TestAnOldNameLeadsToTheRepositoryAndIsReservedForIt(t *testing.T) {
	w := newWorld(t)
	shop := w.mustCreate(t, w.a, "shop")
	shop, err := w.change(t, w.a, shop, git.Change{Name: ptr("store")})
	if err != nil || shop.Name != "store" {
		t.Fatalf("rename: %+v %v", shop, err)
	}
	if f := w.facts(t); f["from"] != "shop" || f["to"] != "store" {
		t.Errorf("facts %v", f)
	}
	got, moved, err := w.find(t, w.a, "SHOP")
	if err != nil || !moved || got.ID != shop.ID || got.Name != "store" {
		t.Fatalf("the old name: %+v moved=%v %v", got, moved, err)
	}
	if _, _, err = w.find(t, w.b, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("another Organization finds the old name: %v", err)
	}

	for _, name := range []string{"shop", "SHOP"} {
		if _, err = w.create(t, w.a, git.NewRepository{Name: name}); !errors.Is(err, git.ErrTaken) || !refusedFor(err, `still leads to the repository "store"`) {
			t.Errorf("a creation at the old name %s: %v", name, err)
		}
	}
	other := w.mustCreate(t, w.a, "other")
	if _, err = w.change(t, w.a, other, git.Change{Name: ptr("shop")}); !errors.Is(err, git.ErrTaken) {
		t.Errorf("a rename onto the old name: %v", err)
	}
}

// An old name is reserved against a restore too, and only in its own Organization.
func TestAnOldNameIsReservedAgainstARestoreAndOnlyInItsOrganization(t *testing.T) {
	w := newWorld(t)
	w.mustChange(t, w.a, w.mustCreate(t, w.a, "shop"), git.Change{Name: ptr("store")})
	gone := w.mustTrash(t, w.a, w.mustCreate(t, w.a, "gone"))
	if _, err := w.restore(t, w.a, gone, "shop"); !errors.Is(err, git.ErrTaken) || !refusedFor(err, "another name") {
		t.Errorf("a restore onto the old name: %v", err)
	}
	if _, err := w.create(t, w.b, git.NewRepository{Name: "shop"}); err != nil {
		t.Errorf("another Organization's name: %v", err)
	}
}

// An old name ends only when someone who may rename the repository releases it, recorded on that repository, and the release
// carries the version read; then the name is free and leads nowhere.
func TestAnOldNameEndsWhenItIsReleasedAndTheReleaseIsRecorded(t *testing.T) {
	w := newWorld(t)
	store := w.mustChange(t, w.a, w.mustCreate(t, w.a, "shop"), git.Change{Name: ptr("store")})
	if _, err := w.release(t, w.a, git.Repository{ID: store.ID, Version: store.Version - 1}, "shop"); !errors.Is(err, git.ErrVersion) {
		t.Errorf("a release from a stale read: %v", err)
	}
	if _, err := w.release(t, w.a, store, "market"); !errors.Is(err, git.ErrInvalid) || !refusedFor(err, "not an old name") {
		t.Errorf("a release of a name that is no old name: %v", err)
	}
	released, err := w.release(t, w.a, store, "SHOP")
	if err != nil || released.Version != store.Version+1 {
		t.Fatalf("release: %+v %v", released, err)
	}
	if k := w.kinds(); k[len(k)-1] != git.KindOldNameReleased {
		t.Errorf("entries %v", k)
	}
	if f := w.facts(t); f["name"] != "shop" {
		t.Errorf("facts %v", f)
	}
	if rows := w.rec.Entries(); rows[len(rows)-1].Target != (entry.Ref{Kind: git.TargetRepository, ID: store.ID}) {
		t.Errorf("target %+v", rows[len(rows)-1].Target)
	}
	if _, _, err = w.find(t, w.a, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a released name leads somewhere: %v", err)
	}
	w.mustCreate(t, w.a, "shop")
}

// With a number of days set, an old name ends that many days after the rename: it leads nowhere, and the repository that takes
// it records that it ended on the repository it led to.
func TestAnOldNameEndsAfterTheDaysSetAndItsEndIsRecorded(t *testing.T) {
	w := newWorld(t)
	h, queue := onDisk(t, git.Config{OldNameDays: 30})
	clk := clock.NewFake(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))
	w.h, w.queue, w.units.Clock = h, queue, clk
	store := w.mustChange(t, w.a, w.mustCreate(t, w.a, "shop"), git.Change{Name: ptr("store")})
	clk.Advance(29 * 24 * time.Hour)
	if _, moved, ferr := w.find(t, w.a, "shop"); ferr != nil || !moved {
		t.Errorf("an old name before its end: moved=%v %v", moved, ferr)
	}
	if _, err := w.create(t, w.a, git.NewRepository{Name: "shop"}); !errors.Is(err, git.ErrTaken) {
		t.Errorf("an old name before its end is taken: %v", err)
	}
	clk.Advance(2 * 24 * time.Hour)
	if _, _, err := w.find(t, w.a, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("an old name after its end: %v", err)
	}
	w.mustCreate(t, w.a, "shop")
	k := w.kinds()
	if len(k) < 3 || k[len(k)-3] != git.KindOldNameExpired || k[len(k)-1] != git.KindCreated {
		t.Errorf("entries %v", k)
	}
	if rows := w.rec.Entries(); rows[len(rows)-3].Target != (entry.Ref{Kind: git.TargetRepository, ID: store.ID}) {
		t.Errorf("target %+v", rows[len(rows)-3].Target)
	}
}

func (w *world) release(t *testing.T, scope tenancy.Scope, r git.Repository, name string) (git.Repository, error) {
	t.Helper()
	var out git.Repository
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.h.ReleaseOldName(ctx, u, r.ID, r.Version, name)
		return err
	})
	return out, err
}

// A rename that changes only the case leaves the repository found by its name; a repository in the trash does not answer at an
// old name.
func TestACaseChangeKeepsTheNameAndTheTrashAnswersAtNoOldName(t *testing.T) {
	w := newWorld(t)
	shop := w.mustChange(t, w.a, w.mustCreate(t, w.a, "store"), git.Change{Name: ptr("Store")})
	if _, _, err := w.find(t, w.a, "store"); err != nil {
		t.Errorf("after a change of case: %v", err)
	}
	w.mustTrash(t, w.a, w.mustChange(t, w.a, shop, git.Change{Name: ptr("market")}))
	if _, _, err := w.find(t, w.a, "store"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a repository in the trash answers at its old name: %v", err)
	}
}

func TestARenameBackToAnOldNameLeavesNoAliasOfIt(t *testing.T) {
	w := newWorld(t)
	r := w.mustChange(t, w.a, w.mustCreate(t, w.a, "one"), git.Change{Name: ptr("two")})
	r = w.mustChange(t, w.a, r, git.Change{Name: ptr("one")})
	if got, moved, ferr := w.find(t, w.a, "one"); ferr != nil || moved || got.ID != r.ID {
		t.Errorf("one: %+v moved=%v %v", got, moved, ferr)
	}
	if got, moved, ferr := w.find(t, w.a, "two"); ferr != nil || !moved || got.ID != r.ID {
		t.Errorf("two: %+v moved=%v %v", got, moved, ferr)
	}
}

func TestAChangeAtAnOldVersionIsRefusedAndChangesNothing(t *testing.T) {
	w := newWorld(t)
	r := w.mustCreate(t, w.a, "shop")
	if _, err := w.setVisibility(t, w.a, r, git.Public); err != nil {
		t.Fatal(err)
	}
	before := len(w.rec.Entries())
	if _, err := w.change(t, w.a, r, git.Change{Name: ptr("other")}); !errors.Is(err, git.ErrVersion) {
		t.Errorf("a change at version 1 after version 2: %v", err)
	}
	if _, err := w.trash(t, w.a, r); !errors.Is(err, git.ErrVersion) {
		t.Errorf("a delete at an old version: %v", err)
	}
	if len(w.rec.Entries()) != before {
		t.Errorf("entries %v", w.kinds())
	}
	if _, _, err := w.find(t, w.a, "other"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("the refused rename happened: %v", err)
	}
}

func TestEachChangeOfARepositoryIsItsOwnEntry(t *testing.T) {
	w := newWorld(t)
	r := w.mustCreate(t, w.a, "shop")
	r, err := w.change(t, w.a, r, git.Change{DefaultBranch: ptr("trunk"), Archived: ptr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if r.Visibility != git.Private || r.DefaultBranch != "trunk" || !r.Archived || r.Version != 2 {
		t.Errorf("changed: %+v", r)
	}
	want := []entry.Kind{git.KindServerRegistered, git.KindRefRuleCreated, git.KindCreated, git.KindDefaultBranchChanged, git.KindArchived}
	if !slices.Equal(w.kinds(), want) {
		t.Errorf("entries %v, want %v", w.kinds(), want)
	}
	r, err = w.change(t, w.a, r, git.Change{Archived: ptr(false)})
	if err != nil || r.Archived || w.kinds()[len(w.kinds())-1] != git.KindUnarchived {
		t.Errorf("unarchive: %+v %v %v", r, err, w.kinds())
	}
	n := len(w.rec.Entries())
	same, err := w.change(t, w.a, r, git.Change{Name: ptr("shop")})
	if err != nil || same.Version != r.Version || len(w.rec.Entries()) != n {
		t.Errorf("a change to the same values changed something: %+v %v %v", same, err, w.kinds())
	}
	if _, err = w.change(t, w.a, r, git.Change{DefaultBranch: ptr("-x")}); !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a bad branch: %v", err)
	}
}

// Ported from the original's trash test: a repository in the trash is listed there and found nowhere else, is restored by its
// own Organization only, is refused onto a taken name in plain words, and is restored under another name.
func TestTheTrashRestoresWhatItHolds(t *testing.T) {
	w := newWorld(t)
	shop := w.mustTrash(t, w.a, w.mustCreate(t, w.a, "shop"))
	if _, _, err := w.find(t, w.a, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a repository in the trash is found: %v", err)
	}
	var page []git.Repository
	err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		page, err = w.h.ListTrash(ctx, u, uuid.Nil, 10)
		return err
	})
	if err != nil || len(page) != 1 || page[0].ID != shop.ID {
		t.Fatalf("trash list: %+v %v", page, err)
	}
	for scope, r := range map[*tenancy.Scope]git.Repository{&w.a: {ID: uuid.New(), Version: shop.Version}, &w.b: shop} {
		if _, err = w.restore(t, *scope, r, ""); !errors.Is(err, git.ErrNotFound) {
			t.Errorf("restore of what the trash does not hold: %v", err)
		}
	}
	w.mustCreate(t, w.a, "shop")
	if _, err = w.restore(t, w.a, shop, ""); !errors.Is(err, git.ErrTaken) || !refusedFor(err, "another name") {
		t.Errorf("restore onto a taken name: %v", err)
	}
	back, err := w.restore(t, w.a, shop, "shop-old")
	if err != nil || back.Name != "shop-old" || back.ID != shop.ID || back.TrashedAt != nil {
		t.Fatalf("restore under another name: %+v %v", back, err)
	}
	if f := w.facts(t); f["name"] != "shop-old" || f["from"] != "shop" {
		t.Errorf("facts %v", f)
	}
}

// Ported from the original's trash test: only a repository in the trash is purged, only with its exact name typed, and once.
func TestTheTrashPurgesOnlyWhatItHoldsWithItsNameTyped(t *testing.T) {
	w := newWorld(t)
	live := w.mustCreate(t, w.a, "shop")
	if err := w.purge(t, w.a, live, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a live repository purged: %v", err)
	}
	gone := w.mustTrash(t, w.a, live)
	for _, confirm := range []string{"", "shop-old", "SHOP"} {
		if err := w.purge(t, w.a, gone, confirm); !errors.Is(err, git.ErrConfirm) {
			t.Errorf("purge typed %q: %v", confirm, err)
		}
	}
	if err := w.purge(t, w.a, gone, "shop"); err != nil {
		t.Fatal(err)
	}
	if k := w.kinds(); k[len(k)-1] != git.KindPurged {
		t.Errorf("entries %v", k)
	}
	if err := w.purge(t, w.a, gone, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("purge twice: %v", err)
	}
	if _, err := w.restore(t, w.a, gone, ""); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("restore after purge: %v", err)
	}
}

func TestTheListIsInNameOrderPagedAndASearchKeepsToItsPrefix(t *testing.T) {
	w := newWorld(t)
	for _, n := range []string{"beta", "Alpha", "al-two", "alpha2", "gamma", "AL_three"} {
		w.mustCreate(t, w.a, n)
	}
	w.mustCreate(t, w.b, "alpha-of-b")
	names := func(prefix string, size int32) []string {
		var out []string
		var after []byte
		for {
			var page []git.Repository
			err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
				page, err = w.h.List(ctx, u, prefix, string(after), size)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range page {
				out = append(out, r.Name)
			}
			if len(page) < int(size) {
				return out
			}
			after = []byte(page[len(page)-1].Name)
		}
	}
	all := []string{"al-two", "AL_three", "Alpha", "alpha2", "beta", "gamma"}
	if got := names("", 2); !slices.Equal(got, all) {
		t.Errorf("list %v, want %v", got, all)
	}
	if got := names("AL", 1); !slices.Equal(got, []string{"al-two", "AL_three", "Alpha", "alpha2"}) {
		t.Errorf("search al: %v", got)
	}
	if got := names("alpha", 10); !slices.Equal(got, []string{"Alpha", "alpha2"}) {
		t.Errorf("search alpha: %v", got)
	}
	if got := names("zz", 10); len(got) != 0 {
		t.Errorf("search zz: %v", got)
	}
}

// Every repository names the Git server that holds its data. An Organization that names none gets its default Git server, made
// with the first repository and recorded, run by the platform and ready, so a person who starts out chooses nothing.
func TestARepositoryThatNamesNoGitServerIsHeldByTheDefaultOne(t *testing.T) {
	w := newWorld(t)
	shop := w.mustCreate(t, w.a, "shop")
	if shop.GitServer == uuid.Nil {
		t.Fatal("a repository held by no Git server")
	}
	if f := w.facts(t); f["git_server"] != shop.GitServer.String() {
		t.Errorf("facts %v", f)
	}
	if k := w.kinds(); fmt.Sprint(k) != fmt.Sprint([]entry.Kind{git.KindServerRegistered, git.KindRefRuleCreated, git.KindCreated}) {
		t.Errorf("entries %v", k)
	}
	if other := w.mustCreate(t, w.a, "other"); other.GitServer != shop.GitServer {
		t.Errorf("a second default Git server: %v and %v", shop.GitServer, other.GitServer)
	}
	servers := w.servers(t, w.a)
	if len(servers) != 1 || servers[0].ID != shop.GitServer || !servers[0].Default || servers[0].RunBy != git.RunByPlatform || servers[0].State != git.ServerReady {
		t.Errorf("servers %+v", servers)
	}
	if b := w.mustCreate(t, w.b, "shop"); b.GitServer == shop.GitServer {
		t.Error("two Organizations share a default Git server record")
	}
}

// A Git server the customer registers waits until it connects; a repository is refused on it until then, and on a Git server
// that is not registered with the Organization at all.
func TestARepositoryIsRefusedOnAGitServerThatIsNotRegisteredOrNotReady(t *testing.T) {
	w := newWorld(t)
	office := w.mustRegister(t, w.a, "office")
	if office.State != git.ServerPending || office.RunBy != git.RunByCustomer || office.Default {
		t.Errorf("a registered Git server: %+v", office)
	}
	if _, err := w.create(t, w.a, git.NewRepository{Name: "edge", GitServer: office.ID}); !errors.Is(err, git.ErrNotAvailable) || !refusedFor(err, "not ready") {
		t.Errorf("a Git server that is not ready: %v", err)
	}
	theirs := w.mustRegister(t, w.b, "theirs")
	for _, id := range []uuid.UUID{uuid.New(), theirs.ID} {
		if _, err := w.create(t, w.a, git.NewRepository{Name: "edge", GitServer: id}); !errors.Is(err, git.ErrInvalid) || !refusedFor(err, "no Git server") {
			t.Errorf("a Git server not registered with the Organization: %v", err)
		}
	}
	if _, _, err := w.find(t, w.a, "edge"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a refused creation left a repository: %v", err)
	}
	if _, err := w.register(t, w.a, "OFFICE"); !errors.Is(err, git.ErrTaken) {
		t.Errorf("a Git server name taken in another case: %v", err)
	}
	if _, err := w.register(t, w.a, "bad name"); !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a bad Git server name: %v", err)
	}
}

func (w *world) register(t *testing.T, scope tenancy.Scope, name string) (git.Server, error) {
	t.Helper()
	var s git.Server
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		s, err = w.h.RegisterServer(ctx, u, name)
		return err
	})
	return s, err
}

func (w *world) mustRegister(t *testing.T, scope tenancy.Scope, name string) git.Server {
	t.Helper()
	s, err := w.register(t, scope, name)
	if err != nil {
		t.Fatalf("register %s: %v", name, err)
	}
	return s
}

func (w *world) servers(t *testing.T, scope tenancy.Scope) []git.Server {
	t.Helper()
	var out []git.Server
	if err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.h.Servers(ctx, u, uuid.Nil, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// refusedFor says whether the error is a refusal of the module whose detail says the words.
func refusedFor(err error, words string) bool {
	r := (*git.Refusal)(nil)
	return errors.As(err, &r) && strings.Contains(r.Detail, words)
}

// A restore or a purge carries the version of the repository read, like every other change: one made from a stale read (the
// repository was restored and deleted again since) is refused and changes nothing.
func TestARestoreOrPurgeFromAStaleReadIsRefused(t *testing.T) {
	w := newWorld(t)
	first := w.mustTrash(t, w.a, w.mustCreate(t, w.a, "shop"))
	back, err := w.restore(t, w.a, first, "")
	if err != nil {
		t.Fatal(err)
	}
	second := w.mustTrash(t, w.a, back)
	if _, err = w.restore(t, w.a, first, ""); !errors.Is(err, git.ErrVersion) {
		t.Errorf("a restore from a stale read: %v", err)
	}
	if err = w.purge(t, w.a, first, "shop"); !errors.Is(err, git.ErrVersion) {
		t.Errorf("a purge from a stale read: %v", err)
	}
	if err = w.purge(t, w.a, second, "shop"); err != nil {
		t.Errorf("a purge at the version read: %v", err)
	}
}

// A repository on the platform's own Git server is refused by a module that keeps no disk: records only are for the Git servers the
// customer runs. Nothing is left behind by the refusal.
func TestARepositoryOnThePlatformGitServerIsRefusedWhenTheModuleKeepsNoDisk(t *testing.T) {
	w := newWorld(t)
	h, err := git.New(git.Config{}) // no disk
	if err != nil {
		t.Fatal(err)
	}
	w.h = h
	if _, err = w.create(t, w.a, git.NewRepository{Name: "shop"}); !errors.Is(err, git.ErrNotAvailable) || !refusedFor(err, "keeps no repositories on disk") {
		t.Fatalf("a repository on the platform's Git server with no disk: %v", err)
	}
	if _, _, err = w.find(t, w.a, "shop"); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("a refused creation left a repository: %v", err)
	}
}

// A repository made on the platform's Git server always leaves its job: the unit that made the record is the unit that queued the
// making of the directory, so the record is never left with neither.
func TestACreatedRepositoryLeavesTheJobThatMakesItsDirectory(t *testing.T) {
	w := newWorld(t)
	w.mustCreate(t, w.a, "shop")
	// Beside it, the later look at the repositories that are waited for (a server of an earlier release ends no wait).
	if got := w.queue.kinds(); fmt.Sprint(got) != fmt.Sprint([]string{git.KindDiskSync, git.KindReconcile}) {
		t.Fatalf("a creation queued %v, want the disk job and the look", got)
	}
}

// A job that gives up on making a repository is surfaced in the ledger and queues the reconciler to look again; one that gives up on
// a removal is surfaced and queues nothing, since a removal is never looked for again.
func TestAGivenUpCreationIsSurfacedAndLooksAgainAndAGivenUpRemovalOnlySurfaces(t *testing.T) {
	w := newWorld(t)
	repo := w.mustCreate(t, w.a, "shop")
	before := len(w.queue.kinds())
	for _, wanted := range []string{git.WantAbsent, git.WantPresent} {
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			return w.h.GiveUp(ctx, u, repo.ID, wanted, errors.New("the disk is full"))
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.queue.kinds()[before:]; fmt.Sprint(got) != fmt.Sprint([]string{git.KindReconcile}) {
		t.Errorf("the give-ups queued %v, want one reconcile, for the creation only", got)
	}
	gaveUp := 0
	for _, k := range w.kinds() {
		if k == git.KindDiskGaveUp {
			gaveUp++
		}
	}
	if gaveUp != 2 {
		t.Errorf("%d give-up entries, want 2: %v", gaveUp, w.kinds())
	}
}

// The visibility is its own operation: it changes only the visibility, records it once with what it was and what it is, takes the
// version like any change, changes nothing when it is already so, and refuses a value that is none.
func TestTheVisibilityIsSetByItsOwnOperationAndRecordedOnce(t *testing.T) {
	w := newWorld(t)
	r := w.mustCreate(t, w.a, "shop")
	if r.Visibility != git.Private {
		t.Fatalf("a repository is made %q, want private", r.Visibility)
	}
	set, err := w.setVisibility(t, w.a, r, git.Public)
	if err != nil || set.Visibility != git.Public || set.Version != r.Version+1 || set.Name != r.Name || set.DefaultBranch != r.DefaultBranch {
		t.Fatalf("set public: %+v %v", set, err)
	}
	if got := w.kinds(); got[len(got)-1] != git.KindVisibilityChanged {
		t.Errorf("entries %v", got)
	}
	n := len(w.rec.Entries())
	same, err := w.setVisibility(t, w.a, set, git.Public)
	if err != nil || same.Version != set.Version || len(w.rec.Entries()) != n {
		t.Errorf("the same visibility changed something: %+v %v %v", same, err, w.kinds())
	}
	if _, err = w.setVisibility(t, w.a, set, "secret"); !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a value that is none: %v", err)
	}
	if _, err = w.setVisibility(t, w.a, r, git.Internal); !errors.Is(err, git.ErrVersion) {
		t.Errorf("a change at an old version: %v", err)
	}
	if _, err = w.setVisibility(t, w.b, set, git.Private); !errors.Is(err, git.ErrNotFound) {
		t.Errorf("another Organization's repository: %v", err)
	}
}

// A restore never shows a repository to more people than it was shown to before the trash: it comes back private, and a repository
// that was not private has the change on the trail, so a maintainer who may restore cannot expose a repository without the
// permission of the visibility.
func TestARestoredRepositoryComesBackPrivateAndTheChangeIsOnTheTrail(t *testing.T) {
	w := newWorld(t)
	for _, v := range []git.Visibility{git.Public, git.Internal} {
		r := w.mustCreate(t, w.a, "shop-"+string(v))
		set, err := w.setVisibility(t, w.a, r, v)
		if err != nil {
			t.Fatal(err)
		}
		trashed, err := w.trash(t, w.a, set)
		if err != nil {
			t.Fatal(err)
		}
		before := len(w.rec.Entries())
		back, err := w.restore(t, w.a, trashed, "")
		if err != nil || back.Visibility != git.Private {
			t.Fatalf("a %s repository restored: %+v %v", v, back, err)
		}
		kinds := w.kinds()
		if len(kinds) != before+2 || kinds[len(kinds)-2] != git.KindRestored || kinds[len(kinds)-1] != git.KindVisibilityChanged {
			t.Errorf("a %s repository restored left %v", v, kinds[before:])
		}
	}
	r := w.mustCreate(t, w.a, "quiet")
	trashed, err := w.trash(t, w.a, r)
	if err != nil {
		t.Fatal(err)
	}
	before := len(w.rec.Entries())
	if back, err := w.restore(t, w.a, trashed, ""); err != nil || back.Visibility != git.Private || len(w.rec.Entries()) != before+1 {
		t.Errorf("a private repository restored: %+v %v %v", back, err, w.kinds())
	}
}

// The default branch is one the secrets of pipelines may be used on, so another is named only with a passkey, and by no word of a provider;
// the other changes ask for none.
func TestAnotherDefaultBranchNeedsAPasskey(t *testing.T) {
	w := newServerWorldWith(t, git.WithEveryRight(git.Module{}), func(c *api.Config) { c.Authenticator = freshWhenAsked{} })
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	change := func(body string, h ...string) answer {
		return w.call(t, "PATCH", "/repositories/payments", body, append([]string{"If-Match", "*", "Idempotency-Key", key()}, h...)...)
	}
	expect(t, "with no passkey", change(`{"default_branch":"next"}`), 401, "code", "step_up_required")
	expect(t, "by the word of a provider", change(`{"default_branch":"next"}`, "X-Test-Fresh", "yes", "X-Test-Provider", "yes"), 401, "code", "step_up_required", "detail~", "add one first")
	expect(t, "it is as it was", w.call(t, "GET", "/repositories/payments", ""), 200, "default_branch", "main")
	expect(t, "the one it has", change(`{"default_branch":"main"}`), 200)
	expect(t, "with a passkey", change(`{"default_branch":"next"}`, "X-Test-Fresh", "yes"), 200, "default_branch", "next")
	read := w.call(t, "GET", "/repositories/payments", "")
	open := func(h ...string) answer {
		return w.call(t, "PUT", "/repositories/payments/default-branch-push", `{"push":"open"}`, append([]string{"If-Match", read.etag, "Idempotency-Key", key()}, h...)...)
	}
	expect(t, "open it with no passkey", open(), 401, "code", "step_up_required")
	expect(t, "open it by the word of a provider", open("X-Test-Fresh", "yes", "X-Test-Provider", "yes"), 401, "code", "step_up_required", "detail~", "add one first")
	expect(t, "open it", open("X-Test-Fresh", "yes"), 200, "default_branch_push", "open")
	expect(t, "another name for it", change(`{"name":"billing"}`), 200, "name", "billing")
}

// The lookup of a repository says when its default branch was last made another, and only then: a new name, or the same branch again, is none.
func TestTheLookupOfARepositorySaysWhenItsDefaultBranchWasSet(t *testing.T) {
	w := newWorld(t)
	r := w.mustCreate(t, w.a, "payments")
	set := func() string {
		t.Helper()
		var at string
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
			found, _, err := w.h.LookupRepo(ctx, u, r.ID)
			at = found.Attributes[git.AttributeDefaultBranchSet]
			if found.Attributes[git.AttributeLastPush] == "" {
				t.Error("the lookup no longer says the number of the last push")
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return at
	}
	change := func(c git.Change) {
		t.Helper()
		var err error
		if r, err = w.change(t, w.a, r, c); err != nil {
			t.Fatal(err)
		}
	}
	change(git.Change{Archived: ptr(true)})
	if at := set(); at != "" {
		t.Errorf("a branch that never changed was set at %q", at)
	}
	change(git.Change{Archived: ptr(false), DefaultBranch: ptr("trunk")})
	first := set()
	if at, err := time.Parse(time.RFC3339Nano, first); err != nil || !at.After(r.CreatedAt) {
		t.Errorf("the branch was set at %q, %v", first, err)
	}
	change(git.Change{DefaultBranch: ptr("trunk"), Archived: ptr(true)})
	if at := set(); at != first {
		t.Errorf("another change moved the time: %q, was %q", at, first)
	}
}
