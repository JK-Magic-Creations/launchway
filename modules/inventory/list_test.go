package inventory_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

// page is one call of the list, rows and where to resume.
func (w *world) page(t *testing.T, who uuid.UUID, scope tenancy.Scope, q inventory.ProjectQuery) (inventory.ProjectList, error) {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 100
	}
	var out inventory.ProjectList
	err := w.as(t, who, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.r.ListProjects(ctx, u, q)
		return err
	})
	return out, err
}

// list is the rows of one call of the list.
func (w *world) list(t *testing.T, who uuid.UUID, scope tenancy.Scope, q inventory.ProjectQuery) ([]inventory.ProjectRow, error) {
	t.Helper()
	got, err := w.page(t, who, scope, q)
	return got.Rows, err
}

// paths are the paths of the Projects a list returned, in order.
func paths(rows []inventory.ProjectRow) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if r.View != nil {
			out = append(out, r.View.Project.Path)
		}
	}
	return out
}

// An Organization that made nothing lists the default Project as the place where nothing has a Project yet, and one with Projects
// and no Product lists them all, under no Product.
func TestTheDefaultProjectIsListedAsNoProjectYet(t *testing.T) {
	w := newWorld(t)
	got, err := w.list(t, alice, w.a, inventory.ProjectQuery{})
	if err != nil || len(got) != 1 || got[0].View == nil || !got[0].View.Project.Default || got[0].View.Product != nil {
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
	for _, r := range got {
		if r.View.Product != nil || r.View.Facts.Source != "" {
			t.Errorf("%s has facts nobody wrote: %+v", r.View.Project.Path, r.View)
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
		row.facts.Owner = &row.who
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
		"a tag with a word":   {alice, inventory.ProjectQuery{Tag: "web", Q: "card"}, []string{"checkout"}},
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
		"four words":        {inventory.ProjectQuery{Q: "a1 b2 c3 d4"}, inventory.ErrInvalid},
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

// A search finds a Project by a word of its path, its description, its support group or its tags, and by the start of its path.
func TestTheSearchFindsProjectsByTheWordsOfThem(t *testing.T) {
	w := newWorld(t)
	w.shop(t)
	for name, c := range map[string]struct {
		q    inventory.ProjectQuery
		want []string
	}{
		"a word of the path":    {inventory.ProjectQuery{Q: "checkout"}, []string{"checkout"}},
		"the start of a path":   {inventory.ProjectQuery{Q: "check"}, []string{"checkout"}},
		"upper case":            {inventory.ProjectQuery{Q: "  CHECKOUT "}, []string{"checkout"}},
		"a word of a text":      {inventory.ProjectQuery{Q: "card"}, []string{"checkout"}},
		"a word of a group":     {inventory.ProjectQuery{Q: "finance"}, []string{"ledger"}},
		"a tag":                 {inventory.ProjectQuery{Q: "pci"}, []string{"checkout", "ledger"}},
		"two words of one":      {inventory.ProjectQuery{Q: "card number"}, []string{"checkout"}},
		"two words of two":      {inventory.ProjectQuery{Q: "card finance"}, []string{}},
		"the start of a word":   {inventory.ProjectQuery{Q: "pc"}, []string{"checkout", "ledger"}},
		"not the start of one":  {inventory.ProjectQuery{Q: "ci"}, []string{}},
		"nothing":               {inventory.ProjectQuery{Q: "zebra"}, []string{}},
		"words that are a path": {inventory.ProjectQuery{Q: "not product"}, []string{"loose"}},
	} {
		got, err := w.list(t, alice, w.a, c.q)
		if err != nil || !slices.Equal(paths(got), c.want) {
			t.Errorf("%s: %v %v, want %v", name, paths(got), err, c.want)
		}
	}
}

// A word that a Project of the facts got from a text that changed is no longer found by the old word, and the path kept beside the
// facts follows the Project at the next change of its facts.
func TestTheSearchFollowsTheFactsAsTheyChange(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	v, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr("Takes the card number."), Tags: &[]string{"pci"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.updateProject(t, w.a, p.ID, v.Facts.Version, inventory.FactsChange{Description: ptr("Renders pages."), Tags: &[]string{}}); err != nil {
		t.Fatal(err)
	}
	for q, want := range map[string][]string{"card": {}, "pci": {}, "renders": {"checkout"}, "pages": {"checkout"}} {
		if got, lerr := w.list(t, alice, w.a, inventory.ProjectQuery{Q: q}); lerr != nil || !slices.Equal(paths(got), want) {
			t.Errorf("%s: %v %v, want %v", q, paths(got), lerr, want)
		}
	}
}

// walkPages pages through the whole list the way a client does, a page of Limit-1 rows at a time: after the last row of a full page,
// or after the entry where a short page says the walk stopped at its budget, until neither is there. It returns every row of every
// page and how many pages were short for the budget.
func (w *world) walkPages(t *testing.T, scope tenancy.Scope, q inventory.ProjectQuery) (rows []inventory.ProjectRow, partials int) {
	t.Helper()
	size := q.Limit - 1
	for range 100_000 {
		got, err := w.page(t, alice, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		var cursor []string
		switch {
		case len(got.Rows) > size:
			got.Rows = got.Rows[:size]
			cursor = got.Rows[size-1].Cursor
		case got.Resume != nil:
			cursor = got.Resume
			partials++
		}
		rows = append(rows, got.Rows...)
		if cursor == nil {
			return rows, partials
		}
		q.AfterPath, q.AfterID = cursor[0], uuid.Nil
		if len(cursor) == 2 {
			q.AfterID = uuid.MustParse(cursor[1])
		}
	}
	t.Fatal("the list did not end")
	return nil, 0
}

// walk pages through the whole list and returns every path in order.
func (w *world) walk(t *testing.T, q inventory.ProjectQuery) []string {
	t.Helper()
	rows, _ := w.walkPages(t, w.a, q)
	return paths(rows)
}
