package inventory_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

func (w *world) list(t *testing.T, who uuid.UUID, scope tenancy.Scope, q inventory.ProjectQuery) ([]inventory.ProjectView, error) {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 100
	}
	var out []inventory.ProjectView
	err := w.as(t, who, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.ListProjects(ctx, u, q)
		return err
	})
	return out, err
}

func paths(vs []inventory.ProjectView) []string {
	out := make([]string, 0, len(vs))
	for _, v := range vs {
		out = append(out, v.Project.Path)
	}
	return out
}

// An Organization that made nothing lists the default Project as the place where nothing has a Project yet, and one with Projects
// and no Product lists them all, under no Product.
func TestTheDefaultProjectIsListedAsNoProjectYet(t *testing.T) {
	w := newWorld(t)
	got, err := w.list(t, alice, w.a, inventory.ProjectQuery{})
	if err != nil || len(got) != 1 || !got[0].Project.Default || got[0].Product != nil {
		t.Fatalf("the Organization that made nothing: %+v %v", got, err)
	}
	if inventory.DefaultProjectTitle != "No project yet" {
		t.Errorf("the default Project is titled %q", inventory.DefaultProjectTitle)
	}
	w.project(t, w.a, uuid.Nil, "checkout")
	w.project(t, w.a, uuid.Nil, "billing")
	got, err = w.list(t, alice, w.a, inventory.ProjectQuery{})
	if err != nil || !slices.Equal(paths(got), []string{"billing", "checkout", "default"}) {
		t.Errorf("Projects with no Product: %v %v", paths(got), err)
	}
	for _, v := range got {
		if v.Product != nil || v.Facts.Source != "" {
			t.Errorf("%s has facts nobody wrote: %+v", v.Project.Path, v)
		}
	}
	if other, oerr := w.list(t, alice, w.b, inventory.ProjectQuery{}); oerr != nil || len(other) != 1 {
		t.Errorf("the other Organization lists only its own: %v %v", paths(other), oerr)
	}
}

// the shop is a small Organization of Projects, Products, owners, tags and stars the filters are tried on.
func (w *world) shop(t *testing.T) map[string]uuid.UUID {
	t.Helper()
	pay, shop := w.mustProduct(t, w.a, "Payments"), w.mustProduct(t, w.a, "Shop")
	ids := map[string]uuid.UUID{"payments": pay.ID, "shop": shop.ID}
	for _, row := range []struct {
		name  string
		facts inventory.FactsChange
		who   uuid.UUID
	}{
		{"checkout", inventory.FactsChange{Product: &pay.ID, Tags: &[]string{"pci", "web"}, Description: ptr("Takes the card number.")}, alice},
		{"ledger", inventory.FactsChange{Product: &pay.ID, Tags: &[]string{"pci"}, SupportGroup: ptr("finance-support")}, bob},
		{"catalog", inventory.FactsChange{Product: &shop.ID, Tags: &[]string{"web"}}, alice},
		{"loose", inventory.FactsChange{Description: ptr("Not in a Product.")}, bob},
	} {
		p := w.project(t, w.a, uuid.Nil, row.name)
		ids[row.name] = p.ID
		if _, err := w.updateProjectAs(t, row.who, w.a, p.ID, 0, row.facts); err != nil {
			t.Fatalf("%s: %v", row.name, err)
		}
	}
	return ids
}

func TestTheListFiltersByProductOwnerTagStarsAndState(t *testing.T) {
	w := newWorld(t)
	ids := w.shop(t)
	if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, ids["ledger"]) }); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		who  uuid.UUID
		q    inventory.ProjectQuery
		want []string
	}{
		"all":                 {alice, inventory.ProjectQuery{}, []string{"catalog", "checkout", "default", "ledger", "loose"}},
		"a Product":           {alice, inventory.ProjectQuery{Product: ids["payments"]}, []string{"checkout", "ledger"}},
		"another Product":     {alice, inventory.ProjectQuery{Product: ids["shop"]}, []string{"catalog"}},
		"an owner":            {alice, inventory.ProjectQuery{Owner: bob}, []string{"ledger", "loose"}},
		"mine":                {alice, inventory.ProjectQuery{Mine: true}, []string{"catalog", "checkout"}},
		"mine for bob":        {bob, inventory.ProjectQuery{Mine: true}, []string{"ledger", "loose"}},
		"a tag":               {alice, inventory.ProjectQuery{Tag: "pci"}, []string{"checkout", "ledger"}},
		"a tag and a Product": {alice, inventory.ProjectQuery{Tag: "web", Product: ids["payments"]}, []string{"checkout"}},
		"starred":             {alice, inventory.ProjectQuery{Starred: true}, []string{"ledger"}},
		"starred for bob":     {bob, inventory.ProjectQuery{Starred: true}, []string{}},
		"starred and mine":    {alice, inventory.ProjectQuery{Starred: true, Mine: true}, []string{}},
		"archived":            {alice, inventory.ProjectQuery{State: inventory.StateArchived}, []string{}},
		"every state":         {alice, inventory.ProjectQuery{State: inventory.StateAll, Tag: "web"}, []string{"catalog", "checkout"}},
	} {
		got, err := w.list(t, c.who, w.a, c.q)
		if err != nil || !slices.Equal(paths(got), c.want) {
			t.Errorf("%s: %v %v, want %v", name, paths(got), err, c.want)
		}
	}
}

func TestTheListRefusesWhatItCannotFilterBy(t *testing.T) {
	w := newWorld(t)
	for name, c := range map[string]struct {
		q    inventory.ProjectQuery
		want error
	}{
		"a state":           {inventory.ProjectQuery{State: "gone"}, inventory.ErrInvalid},
		"a tag":             {inventory.ProjectQuery{Tag: "Not A Tag"}, inventory.ErrInvalid},
		"an owner and mine": {inventory.ProjectQuery{Owner: bob, Mine: true}, inventory.ErrInvalid},
		"a long text":       {inventory.ProjectQuery{Q: string(make([]byte, 101))}, inventory.ErrInvalid},
	} {
		if _, err := w.list(t, alice, w.a, c.q); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	err := w.units.Do(t.Context(), w.a, true, func(ctx context.Context, u *work.Unit) error {
		_, lerr := w.r.ListProjects(ctx, u, inventory.ProjectQuery{Limit: 1, Mine: true})
		return lerr
	})
	if !errors.Is(err, inventory.ErrPerson) {
		t.Errorf("mine for the system: %v", err)
	}
}

// A search finds a Project by its path, its description, its support group, its tags and the name of its Product.
func TestTheSearchFindsProjectsByTheirPathAndTheirFacts(t *testing.T) {
	w := newWorld(t)
	w.shop(t)
	for name, c := range map[string]struct {
		q    inventory.ProjectQuery
		want []string
	}{
		"a path":                {inventory.ProjectQuery{Q: "check"}, []string{"checkout"}},
		"upper case":            {inventory.ProjectQuery{Q: "  CHECK "}, []string{"checkout"}},
		"a description":         {inventory.ProjectQuery{Q: "card number"}, []string{"checkout"}},
		"a support group":       {inventory.ProjectQuery{Q: "finance"}, []string{"ledger"}},
		"a tag":                 {inventory.ProjectQuery{Q: "pci"}, []string{"checkout", "ledger"}},
		"the name of a Product": {inventory.ProjectQuery{Q: "payments"}, []string{"checkout", "ledger"}},
		"a path or a fact":      {inventory.ProjectQuery{Q: "lo"}, []string{"catalog", "loose"}},
		"a text and a filter":   {inventory.ProjectQuery{Q: "pci", Tag: "web"}, []string{"checkout"}},
		"nothing":               {inventory.ProjectQuery{Q: "zebra"}, []string{}},
		"words in no path":      {inventory.ProjectQuery{Q: "not in"}, []string{"loose"}},
		"words and a filter":    {inventory.ProjectQuery{Q: "not in", Tag: "web"}, []string{}},
	} {
		got, err := w.list(t, alice, w.a, c.q)
		if err != nil || !slices.Equal(paths(got), c.want) {
			t.Errorf("%s: %v %v, want %v", name, paths(got), err, c.want)
		}
	}
}

// A filter or a search that selects more Projects than the Organization's setting is refused, not silently cut.
func TestAFilterThatSelectsTooManyIsRefused(t *testing.T) {
	w := newWorld(t)
	w.shop(t)
	if err := w.cellSetting(t, w.a, inventory.SettingMatchLimit, "100"); err != nil {
		t.Fatal(err)
	}
	if err := w.cellSetting(t, w.b, inventory.SettingMatchLimit, "100"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Tag: "pci"}); err != nil {
		t.Fatalf("under the limit: %v", err)
	}
	// The setting's floor is 1, so a value of 1 holds the limit at one Project.
	if err := w.cellSetting(t, w.a, inventory.SettingMatchLimit, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Tag: "pci"}); !errors.Is(err, inventory.ErrLimit) {
		t.Errorf("a filter past the limit: %v", err)
	}
	if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: "pci"}); !errors.Is(err, inventory.ErrLimit) {
		t.Errorf("a search past the limit: %v", err)
	}
}

// With ten thousand Projects, the pages follow each other with no Project twice and none missed, whether the list is the whole
// Organization, a filter or a search, and a Project made between two pages does not disturb the pages after it.
func TestThePagesOfTenThousandProjectsAreStable(t *testing.T) {
	w := newWorld(t)
	org := w.a.Organization().ID()
	projectsfix.WriteTree(t, w.appURL, org, projectsfix.Tree{Tops: 100, Children: 100}, start0())
	all := w.walk(t, inventory.ProjectQuery{Limit: 997})
	seen := map[string]bool{}
	for _, p := range all {
		if seen[p] {
			t.Fatalf("%s is listed twice", p)
		}
		seen[p] = true
	}
	if len(all) != 10_101 && len(all) != 10_100 {
		t.Errorf("%d Projects listed", len(all))
	}
	if !slices.IsSorted(all) {
		t.Error("the pages are not in the order of the paths")
	}
	// A Project made while a person pages through the list shows up where its path sorts and never moves the others.
	first, err := w.list(t, alice, w.a, inventory.ProjectQuery{Limit: 500})
	if err != nil || len(first) != 500 {
		t.Fatal(len(first), err)
	}
	w.project(t, w.a, uuid.Nil, "aaa-late")
	rest, err := w.list(t, alice, w.a, inventory.ProjectQuery{Limit: 500, After: first[len(first)-1].Project.Path})
	if err != nil || rest[0].Project.Path <= first[len(first)-1].Project.Path {
		t.Errorf("the page after: %v %v", paths(rest[:1]), err)
	}
}

// start0 is the time the written trees are stamped with.
func start0() time.Time { return time.Date(2026, 12, 13, 9, 0, 0, 0, time.UTC) }

// walk pages through the whole list and returns every path in order.
func (w *world) walk(t *testing.T, q inventory.ProjectQuery) []string {
	t.Helper()
	var out []string
	for {
		got, err := w.list(t, alice, w.a, q)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, paths(got)...)
		if len(got) < q.Limit {
			return out
		}
		q.After = got[len(got)-1].Project.Path
	}
}
