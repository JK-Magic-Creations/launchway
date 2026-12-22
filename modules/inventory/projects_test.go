package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

func (w *world) updateProject(t *testing.T, scope tenancy.Scope, id uuid.UUID, version int64, c inventory.FactsChange) (inventory.ProjectView, error) {
	t.Helper()
	return w.updateProjectAs(t, alice, scope, id, version, c)
}

func (w *world) updateProjectAs(t *testing.T, who uuid.UUID, scope tenancy.Scope, id uuid.UUID, version int64, c inventory.FactsChange) (inventory.ProjectView, error) {
	t.Helper()
	var v inventory.ProjectView
	err := w.as(t, who, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		v, err = w.r.UpdateProject(ctx, u, id, version, c)
		return err
	})
	return v, err
}

func (w *world) read(t *testing.T, who uuid.UUID, scope tenancy.Scope, id uuid.UUID) (inventory.ProjectView, error) {
	t.Helper()
	var v inventory.ProjectView
	err := w.as(t, who, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		v, err = w.r.ProjectOf(ctx, u, id)
		return err
	})
	return v, err
}

// mustRead reads a Project of the first Organization and fails the test when it cannot.
func (w *world) mustRead(t *testing.T, who, id uuid.UUID) inventory.ProjectView {
	t.Helper()
	v, err := w.read(t, who, w.a, id)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A Project nobody described reads with empty facts at version 0; the first description leaves the owner empty, and what a person wrote
// is marked manual.
func TestTheOwnerStaysEmptyUntilSomeoneSetsIt(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	blank, err := w.read(t, alice, w.a, p.ID)
	if err != nil || blank.Facts.Version != 0 || blank.Facts.Owner != uuid.Nil || blank.Facts.Source != "" || blank.Product != nil {
		t.Fatalf("a Project nobody described: %+v %v", blank, err)
	}
	got, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr("The checkout.")})
	if err != nil || got.Facts.Owner != uuid.Nil || got.Facts.Version != 1 || got.Facts.Description != "The checkout." {
		t.Fatalf("the first description: %+v %v", got, err)
	}
	if got.Facts.Source != "manual" {
		t.Errorf("what a person wrote is marked %q, not manual", got.Facts.Source)
	}
}

// An owner is set by the person who acts, and only by them: nobody else can be named while the members cannot be looked up; once
// there is an owner, only the owner lets go, and a manager cannot take the record and change a field of the owner in the same call.
func TestOwnersAreSetByThePersonWhoActsAndChangedByTheOwner(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Owner: &bob}); !errors.Is(err, inventory.ErrNotAvailable) {
		t.Errorf("another person named owner: %v", err)
	}
	taken, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Owner: &alice})
	if err != nil || taken.Facts.Owner != alice {
		t.Fatalf("a person takes an unowned Project: %+v %v", taken.Facts, err)
	}
	if _, err = w.updateProjectAs(t, bob, w.a, p.ID, taken.Facts.Version, inventory.FactsChange{Owner: &bob}); !errors.Is(err, inventory.ErrNotYours) {
		t.Errorf("another person takes it from the owner: %v", err)
	}
	if _, err = w.updateProjectAs(t, bob, w.a, p.ID, taken.Facts.Version, inventory.FactsChange{Owner: ptr(uuid.Nil)}); !errors.Is(err, inventory.ErrNotYours) {
		t.Errorf("another person clears the owner: %v", err)
	}
	cleared, err := w.updateProject(t, w.a, p.ID, taken.Facts.Version, inventory.FactsChange{Owner: ptr(uuid.Nil)})
	if err != nil || cleared.Facts.Owner != uuid.Nil {
		t.Errorf("the owner lets go: %+v %v", cleared.Facts, err)
	}
}

// Two first writers of the facts of one Project at once: one writes, the other is told the facts changed, and nothing fails otherwise.
func TestTwoFirstWritersOfAProjectsFactsLeaveOneAndATidyRefusal(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	const writers = 8
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for i := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr(fmt.Sprintf("writer %d", i))})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	won := 0
	for err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, inventory.ErrVersion):
			t.Errorf("a writer lost with %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d writers wrote the first facts", won)
	}
}

// The facts are changed at the version read; a stale version is refused and a change that changes nothing writes nothing.
func TestTheFactsOfAProjectChangeAtTheVersionRead(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	first, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr("a"), Importance: ptr("high")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr("b")}); !errors.Is(err, inventory.ErrVersion) {
		t.Errorf("a stale version on facts that exist: %v", err)
	}
	if _, err = w.updateProject(t, w.a, p.ID, 5, inventory.FactsChange{Description: ptr("b")}); !errors.Is(err, inventory.ErrVersion) {
		t.Errorf("a version ahead: %v", err)
	}
	before := len(w.rec.Entries())
	same, err := w.updateProject(t, w.a, p.ID, first.Facts.Version, inventory.FactsChange{Description: ptr("a"), Importance: ptr("high")})
	if err != nil || same.Facts.Version != first.Facts.Version || len(w.rec.Entries()) != before {
		t.Errorf("a change that changes nothing: %+v %v", same.Facts, err)
	}
	if got := w.rec.Entries()[before-1]; got.Kind != "inventory.project_updated" {
		t.Errorf("the last entry: %v", got.Kind)
	}
}

// Every value is held to its bounds: the description, the support group, the importance, the tags and the links.
func TestTheFactsOfAProjectRefuseWhatTheyCannotHold(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	long := strings.Repeat("x", 1001)
	many := make([]string, 21)
	for i := range many {
		many[i] = "t" + strings.Repeat("a", i)
	}
	for name, c := range map[string]inventory.FactsChange{
		"a long description":       {Description: &long},
		"a long group":             {SupportGroup: ptr(strings.Repeat("g", 101))},
		"an importance":            {Importance: ptr("vital")},
		"a bad tag":                {Tags: &[]string{"Not A Tag"}},
		"too many tags":            {Tags: &many},
		"a link of another scheme": {Links: &[]inventory.Link{{Label: "x", URL: "ftp://files.example.com/x"}}},
		"a script link":            {Links: &[]inventory.Link{{Label: "x", URL: "javascript:alert(1)"}}},
		"a link with a user name":  {Links: &[]inventory.Link{{Label: "x", URL: "https://user@example.com/"}}},
		"a link with no label":     {Links: &[]inventory.Link{{Label: "", URL: "https://example.com/"}}},
		"too many links":           {Links: &[]inventory.Link{{Label: "a", URL: "https://a.example.com"}, {Label: "b", URL: "https://b.example.com"}, {Label: "c", URL: "https://c.example.com"}, {Label: "d", URL: "https://d.example.com"}, {Label: "e", URL: "https://e.example.com"}, {Label: "f", URL: "https://f.example.com"}, {Label: "g", URL: "https://g.example.com"}, {Label: "h", URL: "https://h.example.com"}, {Label: "i", URL: "https://i.example.com"}, {Label: "j", URL: "https://j.example.com"}, {Label: "k", URL: "https://k.example.com"}}},
		"no such Product":          {Product: ptr(uuid.New())},
	} {
		if _, err := w.updateProject(t, w.a, p.ID, 0, c); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.read(t, alice, w.a, uuid.New()); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a Project that is not there: %v", err)
	}
	if _, err := w.updateProject(t, w.a, uuid.New(), 0, inventory.FactsChange{Description: ptr("x")}); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a change to a Project that is not there: %v", err)
	}
}

// Tags are kept in lower case, once each, in order; links hold a label and an http or https address.
func TestTagsAndLinksAreKeptTidy(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	links := []inventory.Link{{Label: "Runbook", URL: "https://docs.example.com/checkout"}}
	got, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Tags: &[]string{"Web", "pci", "web"}, Links: &links})
	if err != nil || !slices.Equal(got.Facts.Tags, []string{"pci", "web"}) || !slices.Equal(got.Facts.Links, links) {
		t.Fatalf("tidy: %+v %v", got.Facts, err)
	}
	cleared, err := w.updateProject(t, w.a, p.ID, got.Facts.Version, inventory.FactsChange{Tags: &[]string{}})
	if err != nil || len(cleared.Facts.Tags) != 0 || len(cleared.Facts.Links) != 1 {
		t.Errorf("tags cleared: %+v %v", cleared.Facts, err)
	}
}

// A Project that is archived is frozen, and its facts are read and not changed.
func TestTheFactsOfAnArchivedProjectAreNotChanged(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	if err := w.rec.InOrg(actortest.User(t.Context(), alice, uuid.New()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Update(ctx, tx, w.a, p.ID, projects.Change{Archived: ptr(true)}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr("x")}); !errors.Is(err, inventory.ErrArchived) {
		t.Errorf("a change to an archived Project: %v", err)
	}
	if v, err := w.read(t, alice, w.a, p.ID); err != nil || !v.Project.Frozen {
		t.Errorf("an archived Project is read: %+v %v", v.Project, err)
	}
}

// The facts of a Project of another Organization are neither read nor changed, and its id names nothing here.
func TestTheFactsOfAnotherOrganizationsProjectAreOutOfReach(t *testing.T) {
	w := newWorld(t)
	theirs := w.project(t, w.b, uuid.Nil, "checkout")
	if _, err := w.updateProject(t, w.b, theirs.ID, 0, inventory.FactsChange{Description: ptr("theirs")}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.read(t, alice, w.a, theirs.ID); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a read across the wall: %v", err)
	}
	if _, err := w.updateProject(t, w.a, theirs.ID, 0, inventory.FactsChange{Description: ptr("mine")}); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a change across the wall: %v", err)
	}
	err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, theirs.ID) })
	if !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a star across the wall: %v", err)
	}
	if v, err := w.read(t, alice, w.b, theirs.ID); err != nil || v.Facts.Description != "theirs" {
		t.Errorf("the Project in its own Organization: %+v %v", v.Facts, err)
	}
}

// A star is a person's own bookmark: it is made once, leaves no entry, is taken off, and no one else sees it.
func TestStarsBelongToThePersonWhoMadeThem(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	star := func(who uuid.UUID) error {
		return w.as(t, who, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, p.ID) })
	}
	if err := star(alice); err != nil {
		t.Fatal(err)
	}
	if err := star(alice); err != nil {
		t.Errorf("a second star: %v", err)
	}
	mine, theirs := w.mustRead(t, alice, p.ID), w.mustRead(t, bob, p.ID)
	if !mine.Starred || theirs.Starred {
		t.Errorf("stars seen: alice %v, bob %v", mine.Starred, theirs.Starred)
	}
	if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Unstar(ctx, u, p.ID) }); err != nil {
		t.Fatal(err)
	}
	if again := w.mustRead(t, alice, p.ID); again.Starred {
		t.Error("the star is still there")
	}
	if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Unstar(ctx, u, p.ID) }); err != nil {
		t.Errorf("taking off a star that is not there: %v", err)
	}
	for _, kind := range w.kinds() {
		if strings.HasPrefix(kind, "inventory.") {
			t.Errorf("a star leaves no entry of the module in the ledger, and %s was written", kind)
		}
	}
}

func TestOnlyAPersonStarsAndTheNumberOfStarsIsLimited(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	q := w.project(t, w.a, uuid.Nil, "billing")
	if err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, p.ID) }); !errors.Is(err, inventory.ErrPerson) {
		t.Errorf("a star by the system: %v", err)
	}
	if err := w.cellSetting(t, w.a, inventory.SettingMaxStars, "1"); err != nil {
		t.Fatal(err)
	}
	star := func(id uuid.UUID) error {
		return w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, id) })
	}
	if err := star(p.ID); err != nil {
		t.Fatal(err)
	}
	if err := star(q.ID); !errors.Is(err, inventory.ErrLimit) {
		t.Errorf("a second star past the limit: %v", err)
	}
	if err := star(p.ID); err != nil {
		t.Errorf("a star that is there already at the limit: %v", err)
	}
}

// The same tags given again are no change, whatever order the database's collation gives them.
func TestTheSameTagsAreNoChangeWhateverCollationTheDatabaseHas(t *testing.T) {
	w := newWorldOn(t, testlib.LinguisticDatabaseURL)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	tags := []string{"a-c", "ab"} // in the order of their bytes; a collation that passes punctuation by has them the other way
	got, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Tags: &tags})
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.updateProject(t, w.a, p.ID, got.Facts.Version, inventory.FactsChange{Tags: &tags})
	if err != nil || again.Facts.Version != got.Facts.Version || !slices.Equal(again.Facts.Tags, tags) {
		t.Errorf("the same tags again: version %d, then %+v %v", got.Facts.Version, again.Facts, err)
	}
}
