package tenancy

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

func insertRaw(t testing.TB, pool *data.Pool, slug, name, cell string, key *string) (tenancydb.KernelOrganization, error) {
	t.Helper()
	var out tenancydb.KernelOrganization
	err := raw(t, pool, func(ctx context.Context, q *tenancydb.Queries) (err error) {
		out, err = q.InsertOrganization(ctx, tenancydb.InsertOrganizationParams{ID: newID(t), Slug: slug, Name: name, HomeCell: cell, CreateKey: key})
		return err
	})
	return out, err
}

func TestTheTableRefusesWhatTheSlugGrammarForbids(t *testing.T) {
	pool := testlib.DataPool(t)
	good := []string{"abc", "acme", "acme-corp", "a1b2", "team-42-x", strings.Repeat("a", 40)}
	for i, slug := range good {
		if _, err := insertRaw(t, pool, slug, "Name", "c1", nil); err != nil {
			t.Errorf("good slug %d %q refused: %v", i, slug, err)
		}
	}
	bad := []string{"ab", "Acme", "acme_corp", "-acme", "acme-", "ac--me", "1acme", "acme corp", "acme.corp", "", strings.Repeat("a", 41),
		"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b", "admin", "kernel", "www", "api", "organizations", "undefined"}
	for _, slug := range bad {
		_, err := insertRaw(t, pool, slug, "Name", "c1", nil)
		if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != "organizations_slug_check" {
			t.Errorf("bad slug %q: got kind %d, constraint %q, ok %v, err %v", slug, kind, name, ok, err)
		}
	}
}

func TestTheTableRefusesBadNamesCellsAndKeys(t *testing.T) {
	pool := testlib.DataPool(t)
	short, long := "short", strings.Repeat("k", 129)
	cases := []struct {
		name, constraint string
		slug, org, cell  string
		key              *string
	}{
		{"empty name", "organizations_name_check", "one", "", "c1", nil},
		{"padded name", "organizations_name_check", "two", " Two", "c1", nil},
		{"long name", "organizations_name_check", "three", strings.Repeat("n", 101), "c1", nil},
		{"capital cell", "organizations_home_cell_check", "four", "Four", "C1", nil},
		{"empty cell", "organizations_home_cell_check", "five", "Five", "", nil},
		{"short key", "organizations_create_key_check", "six", "Six", "c1", &short},
		{"long key", "organizations_create_key_check", "seven", "Seven", "c1", &long},
	}
	for _, c := range cases {
		_, err := insertRaw(t, pool, c.slug, c.org, c.cell, c.key)
		if kind, name, ok := data.Violation(err); !ok || kind != data.CheckViolation || name != c.constraint {
			t.Errorf("%s: got kind %d, constraint %q, ok %v", c.name, kind, name, ok)
		}
	}
}

func TestTheTableRefusesAnOrganizationOrAKeyTwice(t *testing.T) {
	pool := testlib.DataPool(t)
	key := "retry-key-1"
	if _, err := insertRaw(t, pool, "first", "First", "c1", &key); err != nil {
		t.Fatal(err)
	}
	_, err := insertRaw(t, pool, "first", "Other", "c1", nil)
	if kind, name, ok := data.Violation(err); !ok || kind != data.UniqueViolation || name != "organizations_slug_key" {
		t.Errorf("same slug: got kind %d, constraint %q, ok %v", kind, name, ok)
	}
	_, err = insertRaw(t, pool, "second", "Second", "c1", &key)
	if kind, name, ok := data.Violation(err); !ok || kind != data.UniqueViolation || name != "organizations_create_key_key" {
		t.Errorf("same key: got kind %d, constraint %q, ok %v", kind, name, ok)
	}
	// Two creations without a key never meet.
	for _, slug := range []string{"keyless-a", "keyless-b"} {
		if _, err = insertRaw(t, pool, slug, "Keyless", "c1", nil); err != nil {
			t.Errorf("%s: %v", slug, err)
		}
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
			o, err := insertRaw(t, pool, fmt.Sprintf("walk-%d", n), "Walk", "c1", nil)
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
			switch kind, _, ok := data.Violation(err); {
			case allowed[[2]string{from, to}] && err != nil:
				t.Errorf("%s -> %s refused: %v", from, to, err)
			case !allowed[[2]string{from, to}] && (!ok || kind != data.CheckViolation):
				t.Errorf("%s -> %s was not refused by a CHECK: %v", from, to, err)
			}
		}
	}
}

func TestAStepRemembersTheStateItLeft(t *testing.T) {
	pool := testlib.DataPool(t)
	o, err := insertRaw(t, pool, "remember", "Remember", "c1", nil)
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
