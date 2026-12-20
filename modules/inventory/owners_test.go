package inventory_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

// lastEntry is the facts of the last entry of a kind, as the ledger holds them, and who wrote it.
func (w *world) lastEntry(t *testing.T, kind string) (facts map[string]any, actor uuid.UUID) {
	t.Helper()
	rows := w.rec.Entries()
	for i := len(rows) - 1; i >= 0; i-- {
		if string(rows[i].Kind) == kind {
			facts = map[string]any{}
			if err := json.Unmarshal(rows[i].Facts, &facts); err != nil {
				t.Fatal(err)
			}
			return facts, rows[i].Actor.Ref
		}
	}
	t.Fatalf("no entry of kind %s in %v", kind, w.kinds())
	return nil, uuid.Nil
}

// asUnit runs fn in a unit of the first Organization in the name of who and returns what it returned.
func asUnit[T any](t *testing.T, w *world, who uuid.UUID, fn func(ctx context.Context, u *work.Unit) (T, error)) (out T, err error) {
	t.Helper()
	err = w.as(t, who, w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		out, e = fn(ctx, u)
		return e
	})
	return out, err
}

// projectOwner clears the owner of a Project (take false) or takes its ownership, in the name of who.
func (w *world) projectOwner(t *testing.T, who, id uuid.UUID, version int64, reason string, take bool) (inventory.ProjectView, error) {
	t.Helper()
	return asUnit(t, w, who, func(ctx context.Context, u *work.Unit) (inventory.ProjectView, error) {
		if take {
			return w.r.TakeProjectOwnership(ctx, u, id, version, reason)
		}
		return w.r.ClearProjectOwner(ctx, u, id, version, reason)
	})
}

// productOwner clears the owner of a Product (take false) or takes its ownership, in the name of who.
func (w *world) productOwner(t *testing.T, who, id uuid.UUID, version int64, reason string, take bool) (inventory.Product, error) {
	t.Helper()
	return asUnit(t, w, who, func(ctx context.Context, u *work.Unit) (inventory.Product, error) {
		if take {
			return w.r.TakeProductOwnership(ctx, u, id, version, reason)
		}
		return w.r.ClearProductOwner(ctx, u, id, version, reason)
	})
}

// The reason is required and bounded, the version is the one read, and a Project that is not there, or is another Organization's, is
// not found.
func TestClearingAnOwnerRefusesWhatItCannotHold(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	owned, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Owner: &alice})
	if err != nil {
		t.Fatal(err)
	}
	v := owned.Facts.Version
	for name, c := range map[string]struct {
		version int64
		reason  string
		want    error
	}{"no reason": {v, "", inventory.ErrInvalid}, "a reason with a space at its end": {v, "gone ", inventory.ErrInvalid},
		"a reason too long": {v, strings.Repeat("a", 201), inventory.ErrInvalid}, "a stale version": {v + 1, "left", inventory.ErrVersion}} {
		if _, err = w.projectOwner(t, bob, p.ID, c.version, c.reason, false); !errors.Is(err, c.want) {
			t.Errorf("clear with %s: %v", name, err)
		}
	}
	if _, err = w.projectOwner(t, bob, uuid.New(), 0, "x", true); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a Project that is not there: %v", err)
	}
	other := w.project(t, w.b, uuid.Nil, "ledger")
	if _, err = w.projectOwner(t, alice, other.ID, 0, "x", true); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a Project of another Organization: %v", err)
	}
	if _, err = w.productOwner(t, bob, uuid.New(), 1, "x", true); !errors.Is(err, inventory.ErrNotFound) {
		t.Errorf("a Product that is not there: %v", err)
	}
}

// ownedProject is a Project alice owns, at the version of its facts.
func (w *world) ownedProject(t *testing.T) (inventory.ProjectView, uuid.UUID) {
	t.Helper()
	p := w.project(t, w.a, uuid.Nil, "checkout")
	owned, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Owner: &alice})
	if err != nil {
		t.Fatal(err)
	}
	return owned, p.ID
}

// When the owner of a Project has left, a person other than the owner cannot change it the usual way, but a holder of the permission
// to configure (which the route holds) clears the owner, with a reason, and the ledger names who did it and who the owner was.
func TestAProjectWhoseOwnerLeftHasItsOwnerCleared(t *testing.T) {
	w := newWorld(t)
	owned, id := w.ownedProject(t)
	if _, err := w.updateProjectAs(t, bob, w.a, id, owned.Facts.Version, inventory.FactsChange{Owner: &bob}); !errors.Is(err, inventory.ErrNotYours) {
		t.Fatalf("another person takes it the usual way: %v", err)
	}
	cleared, err := w.projectOwner(t, bob, id, owned.Facts.Version, "The owner left the company.", false)
	if err != nil || cleared.Facts.Owner != uuid.Nil || cleared.Facts.Version != owned.Facts.Version+1 {
		t.Fatalf("clear: %+v %v", cleared.Facts, err)
	}
	facts, who := w.lastEntry(t, "inventory.owner_cleared")
	if who != bob || facts["reason"] != "The owner left the company." || facts["previous"] != alice.String() || facts["level"] != "project" {
		t.Errorf("the entry of the clearing: %v by %v", facts, who)
	}
	before := len(w.rec.Entries())
	if again, aerr := w.projectOwner(t, bob, id, cleared.Facts.Version, "again", false); aerr != nil || again.Facts.Version != cleared.Facts.Version || len(w.rec.Entries()) != before {
		t.Errorf("clearing an empty owner writes nothing: %+v %v", again.Facts, aerr)
	}
}

// A holder of the permission takes the ownership of a Project whoever owned it, and the one who lost it cannot change it back the
// usual way.
func TestAProjectIsTakenFromItsOwner(t *testing.T) {
	w := newWorld(t)
	owned, id := w.ownedProject(t)
	taken, err := w.projectOwner(t, bob, id, owned.Facts.Version, "I run it now.", true)
	if err != nil || taken.Facts.Owner != bob {
		t.Fatalf("take: %+v %v", taken.Facts, err)
	}
	if facts, who := w.lastEntry(t, "inventory.owner_taken"); who != bob || facts["previous"] != alice.String() || facts["reason"] != "I run it now." {
		t.Errorf("the entry of taking: %v by %v", facts, who)
	}
	if same, serr := w.projectOwner(t, bob, id, taken.Facts.Version, "mine already", true); serr != nil || same.Facts.Version != taken.Facts.Version {
		t.Errorf("taking what is yours changes nothing: %+v %v", same.Facts, serr)
	}
	if _, err = w.updateProjectAs(t, alice, w.a, id, taken.Facts.Version, inventory.FactsChange{Owner: &alice}); !errors.Is(err, inventory.ErrNotYours) {
		t.Errorf("the usual way is still the owner's alone: %v", err)
	}
}

// A Project nobody described has its first facts written by taking it, and is found by its words afterwards; an archived Project, and
// an actor that is not a person, are refused.
func TestTakingAProjectNobodyDescribedAndTheRefusals(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "ledger")
	v, err := w.projectOwner(t, alice, p.ID, 0, "no owner yet", true)
	if err != nil || v.Facts.Owner != alice || v.Facts.Version != 1 || v.Facts.Source != inventory.SourceManual {
		t.Fatalf("take: %+v %v", v.Facts, err)
	}
	if got, lerr := w.list(t, alice, w.a, inventory.ProjectQuery{Mine: true, Q: "ledger"}); lerr != nil || len(got) != 1 {
		t.Errorf("found by its words: %d %v", len(got), lerr)
	}
	err = w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, e := w.r.TakeProjectOwnership(ctx, u, p.ID, v.Facts.Version, "the system")
		return e
	})
	if !errors.Is(err, inventory.ErrPerson) {
		t.Errorf("an actor that is not a person takes ownership: %v", err)
	}
	w.archive(t, w.a, p.ID)
	if _, err = w.projectOwner(t, alice, p.ID, v.Facts.Version, "frozen", true); !errors.Is(err, inventory.ErrArchived) {
		t.Errorf("an archived Project: %v", err)
	}
}

// A Product is cleared the same way, at the version read.
func TestAProductWhoseOwnerLeftHasItsOwnerCleared(t *testing.T) {
	w := newWorld(t)
	p, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments", Owner: alice})
	if err != nil || p.Owner != alice {
		t.Fatalf("the Product: %+v %v", p, err)
	}
	if _, err = w.productOwner(t, bob, p.ID, p.Version, "", false); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("no reason: %v", err)
	}
	if _, err = w.productOwner(t, bob, p.ID, p.Version+4, "left", false); !errors.Is(err, inventory.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	cleared, err := w.productOwner(t, bob, p.ID, p.Version, "The owner left.", false)
	if err != nil || cleared.Owner != uuid.Nil || cleared.Version != p.Version+1 {
		t.Fatalf("clear: %+v %v", cleared, err)
	}
	if facts, who := w.lastEntry(t, "inventory.owner_cleared"); who != bob || facts["level"] != "product" || facts["previous"] != alice.String() {
		t.Errorf("the entry: %v by %v", facts, who)
	}
	if same, serr := w.productOwner(t, bob, p.ID, cleared.Version, "again", false); serr != nil || same.Version != cleared.Version {
		t.Errorf("clearing nothing: %+v %v", same, serr)
	}
}

// A Product is taken at the version read; taking what is yours changes nothing.
func TestAProductIsTakenFromItsOwner(t *testing.T) {
	w := newWorld(t)
	p, err := w.newProduct(t, w.a, inventory.NewProduct{Name: "Payments", Owner: alice})
	if err != nil {
		t.Fatal(err)
	}
	taken, err := w.productOwner(t, bob, p.ID, p.Version, "Mine now.", true)
	if err != nil || taken.Owner != bob {
		t.Fatalf("take: %+v %v", taken, err)
	}
	if facts, who := w.lastEntry(t, "inventory.owner_taken"); who != bob || facts["level"] != "product" || facts["reason"] != "Mine now." || facts["previous"] != alice.String() {
		t.Errorf("the entry of taking: %v by %v", facts, who)
	}
	if same, serr := w.productOwner(t, bob, p.ID, taken.Version, "mine already", true); serr != nil || same.Version != taken.Version {
		t.Errorf("taking what is yours: %+v %v", same, serr)
	}
}

// The four routes are held by inventory.configure, which a maintainer, a reader and a service do not have.
func TestTheOwnerRoutesAreHeldByTheConfigurePermission(t *testing.T) {
	s := newServer(t)
	id := s.w.project(t, s.acme, uuid.Nil, "checkout").ID.String()
	s.owner(t, "POST", "/products", `{"name":"Payments"}`)
	proj, prod := s.owner(t, "GET", "/projects/"+id, ""), s.owner(t, "GET", "/products/payments", "")
	for _, c := range []struct{ path, etag string }{
		{"/projects/" + id + "/owner/take", proj.etag}, {"/projects/" + id + "/owner/clear", proj.etag},
		{"/products/payments/owner/take", prod.etag}, {"/products/payments/owner/clear", prod.etag},
	} {
		for _, token := range []string{"maintainer", "reader", "service"} {
			if got := s.call(t, token, "acme", "POST", c.path, `{"reason":"The owner left."}`, "If-Match", c.etag); got.status != 404 {
				t.Errorf("%s on %s: %d %v", token, c.path, got.status, got.body)
			}
		}
	}
}

// The owner token takes and clears the owner of a Project and of a Product at the version read, with a reason.
func TestTheOwnerRoutesTakeAndClearAtTheVersionRead(t *testing.T) {
	s := newServer(t)
	id := s.w.project(t, s.acme, uuid.Nil, "checkout").ID.String()
	s.owner(t, "POST", "/products", `{"name":"Payments"}`)
	body := `{"reason":"The owner left."}`
	for _, path := range []string{"/projects/" + id, "/products/payments"} {
		cur := s.owner(t, "GET", path, "")
		taken := s.owner(t, "POST", path+"/owner/take", body, "If-Match", cur.etag)
		if taken.status != 200 || field(taken.body, "owner") != alice.String() || taken.etag == "" || taken.etag == cur.etag {
			t.Errorf("take %s: %d %v", path, taken.status, taken.body)
		}
		if stale := s.owner(t, "POST", path+"/owner/clear", body, "If-Match", cur.etag); stale.status != 412 {
			t.Errorf("clear %s at a stale version: %d", path, stale.status)
		}
		if bad := s.owner(t, "POST", path+"/owner/clear", `{"reason":""}`, "If-Match", taken.etag); bad.status != 400 && bad.status != 422 {
			t.Errorf("clear %s with no reason: %d", path, bad.status)
		}
		if cleared := s.owner(t, "POST", path+"/owner/clear", body, "If-Match", taken.etag); cleared.status != 200 || field(cleared.body, "owner") != "" {
			t.Errorf("clear %s: %d %v", path, cleared.status, cleared.body)
		}
		if none := s.owner(t, "POST", path+"/owner/clear", body); none.status != 428 {
			t.Errorf("clear %s with no If-Match: %d", path, none.status)
		}
	}
	for _, path := range []string{"/projects/" + uuid.NewString(), "/products/nothing"} {
		if missing := s.owner(t, "POST", path+"/owner/take", body, "If-Match", `"x"`); missing.status != 404 {
			t.Errorf("%s that is not there: %d", path, missing.status)
		}
	}
}

// archive archives a Project in the kernel.
func (w *world) archive(t *testing.T, scope tenancy.Scope, id uuid.UUID) {
	t.Helper()
	if err := w.rec.InOrg(actortest.User(t.Context(), alice, uuid.New()), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Update(ctx, tx, scope, id, projects.Change{Archived: ptr(true)}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}
