package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

func (w *world) defineScheme(t *testing.T, scope tenancy.Scope, in inventory.NewScheme) (inventory.Scheme, error) {
	t.Helper()
	var s inventory.Scheme
	err := w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		s, err = w.r.DefineScheme(ctx, u, in)
		return err
	})
	return s, err
}

// assetScheme is the scheme the tests use: a number another system gives, of one form, held by one record only.
func assetScheme() inventory.NewScheme {
	return inventory.NewScheme{Key: "asset_id", Label: "Asset id", Pattern: "AS-[0-9]+", Unique: true, Levels: []string{"product", "project"}}
}

func (w *world) mustScheme(t *testing.T, scope tenancy.Scope, in inventory.NewScheme) inventory.Scheme {
	t.Helper()
	s, err := w.defineScheme(t, scope, in)
	if err != nil {
		t.Fatalf("define %s: %v", in.Key, err)
	}
	return s
}

func ids(list ...string) *[]inventory.Identifier {
	out := make([]inventory.Identifier, 0, len(list)/2)
	for i := 0; i+1 < len(list); i += 2 {
		out = append(out, inventory.Identifier{Scheme: list[i], Value: list[i+1]})
	}
	return &out
}

// A scheme is defined with its key, label, pattern and levels; each value is held to them.
func TestASchemeIsDefinedWithWhatItHolds(t *testing.T) {
	w := newWorld(t)
	s := w.mustScheme(t, w.a, assetScheme())
	if s.Key != "asset_id" || !s.Unique || s.Retired || s.Version != 1 || !slices.Equal(s.Levels, []string{"product", "project"}) {
		t.Errorf("the scheme: %+v", s)
	}
	if got := w.kinds(); !slices.Equal(got, []string{"inventory.scheme_defined"}) {
		t.Errorf("entries: %v", got)
	}
	for name, in := range map[string]inventory.NewScheme{
		"a key in upper case":          {Key: "Asset", Label: "x", Levels: []string{"project"}},
		"a key that is taken":          assetScheme(),
		"no label":                     {Key: "other", Label: "", Levels: []string{"project"}},
		"a pattern that is no one":     {Key: "other", Label: "x", Pattern: "(", Levels: []string{"project"}},
		"no level":                     {Key: "other", Label: "x"},
		"a level that is none":         {Key: "other", Label: "x", Levels: []string{"galaxy"}},
		"a required level not allowed": {Key: "other", Label: "x", Levels: []string{"project"}, Required: []string{"product"}},
	} {
		if _, err := w.defineScheme(t, w.a, in); err == nil || (!errors.Is(err, inventory.ErrInvalid) && !errors.Is(err, inventory.ErrTaken)) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := w.defineScheme(t, w.b, assetScheme()); err != nil {
		t.Errorf("the same key in another Organization: %v", err)
	}
}

// A value is checked against the scheme: its pattern, its levels, a retired scheme and a scheme that is not there.
func TestAnIdentifierIsHeldToItsScheme(t *testing.T) {
	w := newWorld(t)
	w.mustScheme(t, w.a, assetScheme())
	w.mustScheme(t, w.a, inventory.NewScheme{Key: "owner_group", Label: "Group", Levels: []string{"product"}})
	p := w.project(t, w.a, uuid.Nil, "checkout")
	for name, c := range map[string]*[]inventory.Identifier{
		"a value that is not of the pattern": ids("asset_id", "XX-1"),
		"a pattern that is half matched":     ids("asset_id", "AS-1 and more"),
		"a scheme that is not there":         ids("nothing", "1"),
		"a scheme of another level":          ids("owner_group", "g"),
		"an empty value":                     ids("asset_id", ""),
	} {
		if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Identifiers: c}); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	got, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-1001")})
	if err != nil || !slices.Equal(got.Identifiers, *ids("asset_id", "AS-1001")) {
		t.Fatalf("a value of the pattern: %+v %v", got.Identifiers, err)
	}
}

// A value of a scheme that asks for it belongs to one record only, whatever the level: a second record, in this Organization, is
// refused; another Organization may hold the same value.
func TestAValueOfAUniqueSchemeBelongsToOneRecord(t *testing.T) {
	w := newWorld(t)
	w.mustScheme(t, w.a, assetScheme())
	w.mustScheme(t, w.b, assetScheme())
	one, two := w.project(t, w.a, uuid.Nil, "one"), w.project(t, w.a, uuid.Nil, "two")
	if _, err := w.updateProject(t, w.a, one.ID, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-7")}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.updateProject(t, w.a, two.ID, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-7")}); !errors.Is(err, inventory.ErrTaken) {
		t.Errorf("a second Project with the value: %v", err)
	}
	if _, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments", Identifiers: *ids("asset_id", "AS-7")}); !errors.Is(err, inventory.ErrTaken) {
		t.Errorf("a Product with the value of a Project: %v", err)
	}
	other := w.project(t, w.b, uuid.Nil, "one")
	if _, err := w.updateProject(t, w.b, other.ID, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-7")}); err != nil {
		t.Errorf("the same value in another Organization: %v", err)
	}
	// Taking the value off one record frees it for another.
	if _, err := w.updateProject(t, w.a, one.ID, 1, inventory.FactsChange{Identifiers: ids()}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.updateProject(t, w.a, two.ID, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-7")}); err != nil {
		t.Errorf("a value that was freed: %v", err)
	}
}

// The database holds the uniqueness: ten writers of one value at once leave exactly one holder.
func TestConcurrentWritersOfOneValueLeaveOneHolder(t *testing.T) {
	w := newWorld(t)
	w.mustScheme(t, w.a, assetScheme())
	const writers = 10
	projects := make([]uuid.UUID, writers)
	for i := range projects {
		projects[i] = w.project(t, w.a, uuid.Nil, fmt.Sprintf("p%d", i)).ID
	}
	errs := make(chan error, writers)
	var wg sync.WaitGroup
	for _, id := range projects {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.updateProject(t, w.a, id, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-9")})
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
		case !errors.Is(err, inventory.ErrTaken):
			t.Errorf("a writer lost with %v", err)
		}
	}
	if won != 1 {
		t.Errorf("%d writers hold the value", won)
	}
}

// A retired scheme keeps its values and takes no new one; retiring again changes nothing; the schemes of another Organization are
// out of reach.
func TestARetiredSchemeKeepsItsValuesAndTakesNoNew(t *testing.T) {
	w := newWorld(t)
	s := w.mustScheme(t, w.a, assetScheme())
	p := w.project(t, w.a, uuid.Nil, "checkout")
	first, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Identifiers: ids("asset_id", "AS-1")})
	if err != nil {
		t.Fatal(err)
	}
	retire := func(scope tenancy.Scope, key string, version int64) (inventory.Scheme, error) {
		var out inventory.Scheme
		rerr := w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.RetireScheme(ctx, u, key, version)
			return err
		})
		return out, rerr
	}
	if _, err = retire(w.b, "asset_id", s.Version); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a scheme of another Organization: %v", err)
	}
	if _, err = retire(w.a, "asset_id", s.Version+5); !errors.Is(err, inventory.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	done, err := retire(w.a, "asset_id", s.Version)
	if err != nil || !done.Retired {
		t.Fatalf("retire: %+v %v", done, err)
	}
	entries := len(w.rec.Entries())
	if again, rerr := retire(w.a, "asset_id", done.Version); rerr != nil || !again.Retired || len(w.rec.Entries()) != entries {
		t.Errorf("retire again: %+v %v", again, rerr)
	}
	if _, err = w.updateProject(t, w.a, p.ID, first.Facts.Version, inventory.FactsChange{Identifiers: ids("asset_id", "AS-1", "asset_id", "AS-2")}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a new value of a retired scheme: %v", err)
	}
	kept, err := w.updateProject(t, w.a, p.ID, first.Facts.Version, inventory.FactsChange{Identifiers: ids("asset_id", "AS-1"), Description: ptr("x")})
	if err != nil || !slices.Equal(kept.Identifiers, *ids("asset_id", "AS-1")) {
		t.Errorf("the value it holds stays: %+v %v", kept.Identifiers, err)
	}
}

// A scheme a level must carry is given to every new record of the level, and its last value is not taken off.
func TestARequiredSchemeIsGivenToNewRecordsAndKept(t *testing.T) {
	w := newWorld(t)
	req := assetScheme()
	req.Required = []string{"product"}
	w.mustScheme(t, w.a, req)
	if _, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments"}); !errors.Is(err, inventory.ErrInvalid) {
		t.Fatalf("a Product with none: %v", err)
	}
	p, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments", Identifiers: *ids("asset_id", "AS-1")})
	if err != nil || !slices.Equal(p.Identifiers, *ids("asset_id", "AS-1")) {
		t.Fatalf("a Product with one: %+v %v", p.Identifiers, err)
	}
	if _, err = w.changeProduct(t, w.a, p, inventory.ProductChange{Identifiers: ids()}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("the last value taken off: %v", err)
	}
	moved, err := w.changeProduct(t, w.a, p, inventory.ProductChange{Identifiers: ids("asset_id", "AS-2")})
	if err != nil || !slices.Equal(moved.Identifiers, *ids("asset_id", "AS-2")) || moved.Version == p.Version {
		t.Errorf("the value changed: %+v %v", moved, err)
	}
	// A Project is not held to a scheme only Products must carry.
	if _, err = w.updateProject(t, w.a, w.project(t, w.a, uuid.Nil, "checkout").ID, 0, inventory.FactsChange{Description: ptr("x")}); err != nil {
		t.Errorf("a Project: %v", err)
	}
}

// A record carries at most the setting's number of identifiers.
func TestARecordCarriesAtMostTheLimitOfIdentifiers(t *testing.T) {
	w := newWorld(t)
	w.mustScheme(t, w.a, inventory.NewScheme{Key: "ref", Label: "Ref", Levels: []string{"project"}})
	if err := w.cellSetting(t, w.a, inventory.SettingMaxIdentifiers, "2"); err != nil {
		t.Fatal(err)
	}
	p := w.project(t, w.a, uuid.Nil, "checkout")
	if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Identifiers: ids("ref", "1", "ref", "2", "ref", "3")}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("three identifiers: %v", err)
	}
	if got, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Identifiers: ids("ref", "1", "ref", "2")}); err != nil || len(got.Identifiers) != 2 {
		t.Errorf("two identifiers: %+v %v", got.Identifiers, err)
	}
}

// The Organization may define as many schemes as its setting allows, and lists them by key and state.
func TestSchemesAreLimitedAndListedByKey(t *testing.T) {
	w := newWorld(t)
	if err := w.cellSetting(t, w.a, inventory.SettingMaxSchemes, "2"); err != nil {
		t.Fatal(err)
	}
	w.mustScheme(t, w.a, inventory.NewScheme{Key: "b_ref", Label: "B", Levels: []string{"project"}})
	w.mustScheme(t, w.a, inventory.NewScheme{Key: "a_ref", Label: "A", Levels: []string{"project"}})
	if _, err := w.defineScheme(t, w.a, inventory.NewScheme{Key: "c_ref", Label: "C", Levels: []string{"project"}}); !errors.Is(err, inventory.ErrLimit) {
		t.Errorf("a third scheme: %v", err)
	}
	var got, none []inventory.Scheme
	if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		if got, err = w.r.ListSchemes(ctx, u, "", "", 10); err != nil {
			return err
		}
		none, err = w.r.ListSchemes(ctx, u, "retired", "", 10)
		return err
	}); err != nil || len(got) != 2 || got[0].Key != "a_ref" || len(none) != 0 {
		t.Errorf("the lists: %+v %+v %v", got, none, err)
	}
	if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, lerr := w.r.ListSchemes(ctx, u, "gone", "", 10)
		return lerr
	}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a state that is none: %v", err)
	}
	var theirs []inventory.Scheme
	if err := w.as(t, alice, w.b, true, func(ctx context.Context, u *work.Unit) (err error) {
		theirs, err = w.r.ListSchemes(ctx, u, "", "", 10)
		return err
	}); err != nil || len(theirs) != 0 {
		t.Errorf("another Organization's schemes: %+v %v", theirs, err)
	}
}
