package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

func newID(t testing.TB) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// raw runs fn on a transaction bound to no Organization, straight on the queries: the tests of the table use it to
// show what the database itself refuses, whatever the Go code would have let through.
func raw(t testing.TB, pool *data.Pool, fn func(ctx context.Context, q *tenancydb.Queries) error) error {
	t.Helper()
	return pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return fn(ctx, tenancydb.New(tx))
	})
}

func insertRaw(t testing.TB, pool *data.Pool, slug, name, cell string) (tenancydb.KernelOrganization, error) {
	t.Helper()
	var out tenancydb.KernelOrganization
	err := raw(t, pool, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		out, err = q.InsertOrganization(ctx, tenancydb.InsertOrganizationParams{ID: newID(t), Slug: slug, Name: name, HomeCell: cell})
		return err
	})
	return out, err
}

func TestTheTableRefusesWhatTheSlugGrammarForbids(t *testing.T) {
	pool := testlib.DataPool(t)
	good := []string{"abc", "acme", "acme-corp", "a1b2", "team-42-x", strings.Repeat("a", 40)}
	for i, slug := range good {
		if _, err := insertRaw(t, pool, slug, "Name", "c1"); err != nil {
			t.Errorf("good slug %d %q refused: %v", i, slug, err)
		}
	}
	bad := []string{"ab", "Acme", "acme_corp", "-acme", "acme-", "ac--me", "1acme", "acme corp", "acme.corp", "", strings.Repeat("a", 41),
		"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b"}
	for _, slug := range bad {
		_, err := insertRaw(t, pool, slug, "Name", "c1")
		if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != "organizations_slug_check" {
			t.Errorf("bad slug %q: got kind %d, constraint %q, ok %v, err %v", slug, kind, name, ok, err)
		}
	}
}

func TestTheTableRefusesBadNamesAndCells(t *testing.T) {
	pool := testlib.DataPool(t)
	cases := []struct {
		name, constraint string
		slug, org, cell  string
	}{
		{"empty name", "organizations_name_check", "one", "", "c1"},
		{"padded name", "organizations_name_check", "two", " Two", "c1"},
		{"long name", "organizations_name_check", "three", strings.Repeat("n", 101), "c1"},
		{"capital cell", "organizations_home_cell_check", "four", "Four", "C1"},
		{"empty cell", "organizations_home_cell_check", "five", "Five", ""},
	}
	for _, c := range cases {
		_, err := insertRaw(t, pool, c.slug, c.org, c.cell)
		if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != c.constraint {
			t.Errorf("%s: got kind %d, constraint %q, ok %v", c.name, kind, name, ok)
		}
	}
}

func TestTheTableRefusesAnOrganizationTwice(t *testing.T) {
	pool := testlib.DataPool(t)
	if _, err := insertRaw(t, pool, "first", "First", "c1"); err != nil {
		t.Fatal(err)
	}
	_, err := insertRaw(t, pool, "first", "Other", "c1")
	if kind, name, ok := data.Violation(err); !ok || kind != data.UniqueViolation || name != "organizations_slug_key" {
		t.Errorf("same slug: got kind %d, constraint %q, ok %v", kind, name, ok)
	}
}

func step(t testing.TB, pool *data.Pool, id uuid.UUID, from []string, to string) (tenancydb.KernelOrganization, error) {
	t.Helper()
	var out tenancydb.KernelOrganization
	err := raw(t, pool, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		out, err = q.TransitionOrganization(ctx, tenancydb.TransitionOrganizationParams{ID: id, HomeCell: "c1", ToState: to, FromStates: from})
		return err
	})
	return out, err
}

func TestTheTableAllowsOnlyTheStepsOnTheLineOfStates(t *testing.T) {
	pool := testlib.DataPool(t)
	all := []string{"active", "suspended", "deleting", "deleted"}
	// Every ordered pair of states: the database accepts the steps of the line and refuses the rest, even when the
	// statement itself claims the change is fine for every state.
	allowed := map[[2]string]bool{
		{"active", "suspended"}: true, {"active", "deleting"}: true, {"suspended", "active"}: true,
		{"suspended", "deleting"}: true, {"deleting", "deleted"}: true,
	}
	path := map[string][]string{ // how to bring a fresh row to each state
		"active": nil, "suspended": {"suspended"}, "deleting": {"deleting"}, "deleted": {"deleting", "deleted"},
	}
	n := 0
	for _, from := range all {
		for _, to := range all {
			n++
			o, err := insertRaw(t, pool, fmt.Sprintf("walk-%d", n), "Walk", "c1")
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range path[from] {
				if _, err = step(t, pool, o.ID, all, s); err != nil {
					t.Fatalf("reach %s: %v", from, err)
				}
			}
			_, err = step(t, pool, o.ID, all, to)
			if CanStep(State(from), State(to)) != allowed[[2]string{from, to}] {
				t.Errorf("%s -> %s: the code and the table disagree about the line of states", from, to)
			}
			judgeStep(t, from, to, allowed[[2]string{from, to}], err)
		}
	}
}

func TestAStepRemembersTheStateItLeft(t *testing.T) {
	pool := testlib.DataPool(t)
	o, err := insertRaw(t, pool, "remember", "Remember", "c1")
	if err != nil {
		t.Fatal(err)
	}
	if o.State != "active" || o.PreviousState != nil {
		t.Fatalf("a new Organization is %q after %v: want active after nothing", o.State, o.PreviousState)
	}
	o, err = step(t, pool, o.ID, []string{"active"}, "suspended")
	if err != nil || o.State != "suspended" || o.PreviousState == nil || *o.PreviousState != "active" {
		t.Fatalf("got %+v, %v", o, err)
	}
}

// judgeStep says whether the database did right by one step: a step that is not a change is accepted, a step of the line is
// accepted, any other is refused by the guard.
func judgeStep(t *testing.T, from, to string, allowed bool, err error) {
	t.Helper()
	switch kind, name, ok := data.Violation(err); {
	case from == to && err != nil:
		t.Errorf("%s -> %s (no change) refused: %v", from, to, err)
	case from != to && allowed && err != nil:
		t.Errorf("%s -> %s refused: %v", from, to, err)
	case from != to && !allowed && (!ok || kind != data.CheckViolation || name != "organizations_step"):
		t.Errorf("%s -> %s was not refused by the guard: %v", from, to, err)
	}
}
