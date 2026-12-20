package inventory_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

func (w *world) newProduct(t *testing.T, scope tenancy.Scope, in inventory.NewProduct) (inventory.Product, error) {
	t.Helper()
	var p inventory.Product
	err := w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.r.CreateProduct(ctx, u, in)
		return err
	})
	return p, err
}

func (w *world) mustProduct(t *testing.T, scope tenancy.Scope, name string) inventory.Product {
	t.Helper()
	p, err := w.newProduct(t, scope, inventory.NewProduct{Name: name})
	if err != nil {
		t.Fatalf("create %s: %v", name, err)
	}
	return p
}

func (w *world) changeProduct(t *testing.T, scope tenancy.Scope, p inventory.Product, c inventory.ProductChange) (inventory.Product, error) {
	t.Helper()
	var out inventory.Product
	err := w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.UpdateProduct(ctx, u, p.ID, p.Version, c)
		return err
	})
	return out, err
}

// A Product is made with a short name taken from its name and the person who makes it as its owner; the record and its entry
// commit together.
func TestAProductIsMadeWithItsDefaultsAndAnEntry(t *testing.T) {
	w := newWorld(t)
	p := w.mustProduct(t, w.a, "Card Payments")
	if p.Slug != "card-payments" || p.Owner != alice || p.Version != 1 || p.Archived || p.Source != inventory.SourceManual {
		t.Errorf("the Product: %+v", p)
	}
	if got := w.kinds(); !slices.Equal(got, []string{"inventory.product_created"}) {
		t.Errorf("entries: %v", got)
	}
}

// The short name is unique in the Organization; another Organization may take the same one.
func TestTheShortNameIsUniqueInTheOrganization(t *testing.T) {
	w := newWorld(t)
	w.mustProduct(t, w.a, "Payments")
	if _, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Other payments", Slug: "payments"}); !errors.Is(err, inventory.ErrTaken) {
		t.Errorf("the same short name: %v", err)
	}
	w.mustProduct(t, w.b, "Payments")
}

// Each value is held to its bounds: the name, the short name, the description and the importance.
func TestAProductRefusesWhatItCannotHold(t *testing.T) {
	w := newWorld(t)
	for name, in := range map[string]inventory.NewProduct{
		"no name":                         {Name: ""},
		"a space at the end":              {Name: "Payments "},
		"a control char":                  {Name: "Pay\x01ments"},
		"a long name":                     {Name: strings.Repeat("n", 101)},
		"a bad short name":                {Name: "Payments", Slug: "Pay ments"},
		"a long summary":                  {Name: "Payments", Description: strings.Repeat("d", 1001)},
		"an importance":                   {Name: "Payments", Importance: "vital"},
		"nothing to make a short name of": {Name: "***"},
	} {
		if _, err := w.newProduct(t, w.a, in); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The Organization may hold as many Products as its setting allows; another Organization keeps its own count.
func TestTheLimitOfProductsIsHeld(t *testing.T) {
	w := newWorld(t)
	if err := w.cellSetting(t, w.a, inventory.SettingMaxProducts, "2"); err != nil {
		t.Fatal(err)
	}
	w.mustProduct(t, w.a, "one")
	w.mustProduct(t, w.a, "two")
	if _, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "three"}); !errors.Is(err, inventory.ErrLimit) {
		t.Errorf("a third Product past the limit: %v", err)
	}
	w.mustProduct(t, w.b, "one")
	w.mustProduct(t, w.b, "two")
	w.mustProduct(t, w.b, "three")
}

// A change is made at the version that was read; a stale version is refused, a change to the values a Product has writes nothing,
// and the entry names the fields, never the values.
func TestAProductChangesAtTheVersionReadAndNamesOnlyTheFields(t *testing.T) {
	w := newWorld(t)
	p := w.mustProduct(t, w.a, "Payments")
	got, err := w.changeProduct(t, w.a, p, inventory.ProductChange{Description: ptr("Takes money."), Importance: ptr("high")})
	if err != nil || got.Version != 2 || got.Description != "Takes money." || got.Importance != "high" {
		t.Fatalf("change: %+v %v", got, err)
	}
	if _, err = w.changeProduct(t, w.a, p, inventory.ProductChange{Description: ptr("again")}); !errors.Is(err, inventory.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	before := len(w.rec.Entries())
	same, err := w.changeProduct(t, w.a, got, inventory.ProductChange{Description: ptr("Takes money.")})
	if err != nil || same.Version != 2 || len(w.rec.Entries()) != before {
		t.Errorf("a change that changes nothing: %+v %v, %d entries", same, err, len(w.rec.Entries())-before)
	}
	last := w.rec.Entries()[before-1]
	if last.Kind != "inventory.product_changed" || strings.Contains(string(last.Facts), "Takes money") {
		t.Errorf("the last entry: %v %v", last.Kind, last.Facts)
	}
	cleared, err := w.changeProduct(t, w.a, got, inventory.ProductChange{Importance: ptr(""), Owner: ptr(uuid.Nil)})
	if err != nil || cleared.Importance != "" || cleared.Owner != uuid.Nil {
		t.Errorf("clear: %+v %v", cleared, err)
	}
}

// An archived Product keeps its record and takes no more Projects; it is listed by state and comes back out of the archive.
func TestAnArchivedProductTakesNoMoreProjects(t *testing.T) {
	w := newWorld(t)
	p := w.mustProduct(t, w.a, "Payments")
	proj := w.project(t, w.a, uuid.Nil, "checkout")
	archived, err := w.changeProduct(t, w.a, p, inventory.ProductChange{Archived: ptr(true)})
	if err != nil || !archived.Archived {
		t.Fatalf("archive: %+v %v", archived, err)
	}
	if _, err = w.updateProject(t, w.a, proj.ID, 0, inventory.FactsChange{Product: &p.ID}); !errors.Is(err, inventory.ErrArchived) {
		t.Errorf("a Project given an archived Product: %v", err)
	}
	var active, gone []inventory.Product
	if err = w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		if active, err = w.r.ListProducts(ctx, u, "active", "", 10); err != nil {
			return err
		}
		gone, err = w.r.ListProducts(ctx, u, "archived", "", 10)
		return err
	}); err != nil || len(active) != 0 || len(gone) != 1 {
		t.Errorf("the lists: %v %v %v", active, gone, err)
	}
	back, err := w.changeProduct(t, w.a, archived, inventory.ProductChange{Archived: ptr(false)})
	if err != nil || back.Archived {
		t.Errorf("unarchive: %+v %v", back, err)
	}
	if got := w.kinds(); !slices.Contains(got, "inventory.product_archived") || !slices.Contains(got, "inventory.product_unarchived") {
		t.Errorf("entries: %v", got)
	}
}

// A Product of one Organization is not found in another, and cannot be given to a Project there.
func TestAProductOfAnotherOrganizationIsNotFoundAndNotUsable(t *testing.T) {
	w := newWorld(t)
	theirs := w.mustProduct(t, w.b, "Payments")
	err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, ferr := w.r.Product(ctx, u, theirs.Slug)
		return ferr
	})
	if !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("read across the wall: %v", err)
	}
	proj := w.project(t, w.a, uuid.Nil, "checkout")
	if _, err = w.updateProject(t, w.a, proj.ID, 0, inventory.FactsChange{Product: &theirs.ID}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a Project given another Organization's Product: %v", err)
	}
	if err = w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.r.UpdateProduct(ctx, u, theirs.ID, theirs.Version, inventory.ProductChange{Name: ptr("mine now")})
		return uerr
	}); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a change across the wall: %v", err)
	}
	var page []inventory.Product
	if err = w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		page, err = w.r.ListProducts(ctx, u, "", "", 10)
		return err
	}); err != nil || len(page) != 0 {
		t.Errorf("the list of the first Organization: %v %v", page, err)
	}
	if _, err = w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments"}); err != nil {
		t.Errorf("the same name in this Organization: %v", err)
	}
}
