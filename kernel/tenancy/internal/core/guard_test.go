package core

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// logins are the two ways to write the table outside the tenancy part's code: as the owner of the database and as the
// application login, with no binding and no transaction of the data layer.
func logins(t *testing.T) (c *Cell, byLogin map[string]data.DBTX) {
	t.Helper()
	url := testlib.DatabaseURL(t, fixture.Source())
	pool, err := data.Open(t.Context(), data.Config{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return cellOn(t, pool, "c1"), map[string]data.DBTX{"owner": testlib.OwnerHandle(t, url), "application": testlib.AppHandle(t, url)}
}

func refusedBy(t *testing.T, what string, err error, constraint string) {
	t.Helper()
	if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != constraint {
		t.Errorf("%s: got kind %d, constraint %q, ok %v, err %v: want a check violation of %s", what, kind, name, ok, err, constraint)
	}
}

// Every illegal step, written by hand as the owner and as the application login, is refused by the table's own guard; every
// legal one is accepted. Nothing revives a deleted Organization.
func TestTheDatabaseRefusesEveryIllegalStepWhoeverWritesIt(t *testing.T) {
	c, byLogin := logins(t)
	all := []State{Active, Suspended, Deleting, Deleted}
	path := map[State][]State{Active: nil, Suspended: {Suspended}, Deleting: {Deleting}, Deleted: {Deleting, Deleted}}
	n := 0
	for login, db := range byLogin {
		for _, from := range all {
			for _, to := range all {
				if from == to {
					continue
				}
				n++
				o := mustCreate(t, c, fmt.Sprintf("guard-%d", n))
				for _, step := range path[from] {
					if _, err := organizationsfix.New(db).ForceState(t.Context(), organizationsfix.ForceStateParams{ID: o.ID(), State: string(step)}); err != nil {
						t.Fatalf("%s reaching %s: %v", login, from, err)
					}
				}
				_, err := organizationsfix.New(db).ForceState(t.Context(), organizationsfix.ForceStateParams{ID: o.ID(), State: string(to)})
				what := fmt.Sprintf("%s: %s -> %s", login, from, to)
				if CanStep(from, to) {
					if err != nil {
						t.Errorf("%s was refused: %v", what, err)
					}
					continue
				}
				refusedBy(t, what, err, "organizations_step")
				if got, gerr := c.GetByID(t.Context(), o.ID()); gerr != nil || got.State() != from {
					t.Errorf("%s: the refused step changed the state to %s (%v)", what, got.State(), gerr)
				}
			}
		}
	}
}

func TestAHandWrittenPreviousStateIsReplacedByTheRealOne(t *testing.T) {
	c, byLogin := logins(t)
	for login, db := range byLogin {
		o := mustCreate(t, c, "forged-"+login)
		forged := "suspended"
		row, err := organizationsfix.New(db).ForceState(t.Context(), organizationsfix.ForceStateParams{ID: o.ID(), State: "deleting", PreviousState: &forged})
		if err != nil || row != "deleting" {
			t.Fatalf("%s: %q, %v", login, row, err)
		}
		var prev *string
		if err = raw(t, c.pool, func(ctx context.Context, q *tenancydb.Queries) error {
			r, gerr := q.GetOrganizationByID(ctx, o.ID())
			prev = r.PreviousState
			return gerr
		}); err != nil || prev == nil || *prev != "active" {
			t.Errorf("%s: the previous state is %v, %v: want the state the row had (active)", login, prev, err)
		}
	}
}

func TestAnOrganizationKeepsItsAddressAndIsNeverRemovedWhoeverWrites(t *testing.T) {
	c, byLogin := logins(t)
	for login, db := range byLogin {
		o := mustCreate(t, c, "address-"+login)
		q := organizationsfix.New(db)
		refusedBy(t, login+": a new slug", q.RewriteSlug(t.Context(), organizationsfix.RewriteSlugParams{ID: o.ID(), Slug: "moved-away"}), "organizations_immutable")
		refusedBy(t, login+": a new cell", q.RewriteHomeCell(t.Context(), organizationsfix.RewriteHomeCellParams{ID: o.ID(), HomeCell: "c2"}), "organizations_immutable")
		refusedBy(t, login+": a new id", q.RewriteID(t.Context(), organizationsfix.RewriteIDParams{ID: o.ID(), NewID: uuid.New()}), "organizations_immutable")
		refusedBy(t, login+": removal", q.RemoveOrganization(t.Context(), o.ID()), "organizations_never_removed")
		if got, err := c.GetBySlug(t.Context(), o.Slug()); err != nil || got != o {
			t.Errorf("%s: the Organization changed: %+v, %v", login, got, err)
		}
	}
}

func TestADeletedOrganizationKeepsItsSlugAndCannotBeRevived(t *testing.T) {
	c, byLogin := logins(t)
	o := mustCreate(t, c, "gone-for-good")
	if _, err := c.BeginDeletion(t.Context(), o.ID()); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Sweep(t.Context(), o.ID(), SweepOptions{}); err != nil {
		t.Fatal(err)
	}
	for login, db := range byLogin {
		_, err := organizationsfix.New(db).ForceState(t.Context(), organizationsfix.ForceStateParams{ID: o.ID(), State: "active"})
		refusedBy(t, login+": revival", err, "organizations_step")
	}
	if _, err := c.Create(t.Context(), CreateParams{Slug: "gone-for-good", Name: "Again"}); !errors.Is(err, ErrConflict) {
		t.Errorf("the slug of a deleted Organization was given out again: %v", err)
	}
}

func TestTheGuardRefusesAReservedSlugWrittenByHand(t *testing.T) {
	c, byLogin := logins(t)
	mustCreate(t, c, "seeds-the-list")
	for login, db := range byLogin {
		err := organizationsfix.New(db).InsertWithSlug(t.Context(), organizationsfix.InsertWithSlugParams{ID: newID(t), Slug: "security"})
		refusedBy(t, login+": a reserved slug", err, "organizations_slug_reserved")
	}
}

// A new row begins at the start of the line: active, with no previous state. Anything else is refused, as the owner and as
// the application login, and the legal start is accepted.
func TestANewOrganizationIsActiveWithNoPreviousStateWhoeverWritesIt(t *testing.T) {
	c, byLogin := logins(t)
	mustCreate(t, c, "seeds-the-list")
	active, deleting := "active", "deleting"
	for login, db := range byLogin {
		q := organizationsfix.New(db)
		for name, c := range map[string]struct {
			state    string
			previous *string
		}{
			"suspended": {"suspended", nil}, "deleting": {"deleting", nil}, "deleted": {"deleted", &deleting},
			"active with a previous state": {"active", &active}, "suspended after active": {"suspended", &active},
		} {
			err := q.InsertWithState(t.Context(), organizationsfix.InsertWithStateParams{ID: newID(t), Slug: "new-" + fmt.Sprint(len(name)) + login, State: c.state, PreviousState: c.previous})
			refusedBy(t, login+": a new Organization that is "+name, err, "organizations_new_active")
		}
		if err := q.InsertWithState(t.Context(), organizationsfix.InsertWithStateParams{ID: newID(t), Slug: "fresh-" + login, State: "active"}); err != nil {
			t.Errorf("%s: an active Organization with no previous state was refused: %v", login, err)
		}
	}
}

// The participants of a deletion are written with the step to deleting and with nothing else, and never change afterwards:
// whoever writes the table, the guard refuses them on a new row, on any other change, and once written; the CHECK refuses a
// list that is not of slugs or is too long.
func TestTheParticipantsOfADeletionAreWrittenOnlyWithTheStepToDeletingWhoeverWrites(t *testing.T) {
	c, byLogin := logins(t)
	mustCreate(t, c, "seeds-the-list")
	two := []string{"keys", "blob"}
	n := 0
	for login, db := range byLogin {
		q := organizationsfix.New(db)
		force := func(o Organization, state string, erasers []string) error {
			_, err := q.ForceErasers(t.Context(), organizationsfix.ForceErasersParams{ID: o.ID(), State: state, Erasers: erasers})
			return err
		}
		next := func() Organization {
			n++
			return mustCreate(t, c, fmt.Sprintf("erasers-%d", n))
		}
		err := q.InsertWithErasers(t.Context(), organizationsfix.InsertWithErasersParams{ID: newID(t), Slug: "new-with-erasers-" + login, Erasers: two})
		refusedBy(t, login+": a new Organization with participants", err, "organizations_new_active")

		o := next()
		refusedBy(t, login+": participants on an active Organization", force(o, "active", two), "organizations_erasers_fixed")
		refusedBy(t, login+": participants with a suspension", force(o, "suspended", two), "organizations_erasers_fixed")
		for name, bad := range map[string][]string{
			"not a slug": {"Blob Store"}, "empty name": {""}, "a null": {"keys", "NULL"},
			"thirty-three": slices.Repeat([]string{"k"}, 33),
		} {
			refusedBy(t, login+": participants that are "+name, force(o, "deleting", bad), "organizations_erasers_check")
		}
		if err = force(o, "deleting", slices.Repeat([]string{"k"}, 32)); err != nil {
			t.Errorf("%s: thirty-two participants with the step to deleting were refused: %v", login, err)
		}
		refusedBy(t, login+": participants changed while deleting", force(o, "deleting", two), "organizations_erasers_fixed")
		refusedBy(t, login+": participants changed with the step to deleted", force(o, "deleted", two), "organizations_erasers_fixed")

		o = next()
		if err = force(o, "deleting", two); err != nil {
			t.Errorf("%s: participants with the step to deleting were refused: %v", login, err)
		}
		if err = force(o, "deleted", two); err != nil {
			t.Errorf("%s: the step to deleted that kept the participants was refused: %v", login, err)
		}
	}
}
