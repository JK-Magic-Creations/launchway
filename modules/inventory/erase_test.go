package inventory_test

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

// fill gives an Organization something in every table of the module, and more than one batch of Projects with facts, tags, stars,
// identifiers, values and words.
func (w *world) fill(t *testing.T, scope tenancy.Scope) {
	t.Helper()
	w.mustScheme(t, scope, assetScheme())
	w.mustField(t, scope, inventory.NewField{Level: "project", Key: "note", Label: "Note", Type: "text"})
	w.mustField(t, scope, inventory.NewField{Level: "product", Key: "note", Label: "Note", Type: "text"})
	if err := w.setLevelNamesIn(t, scope); err != nil {
		t.Fatal(err)
	}
	prod, err := w.newProduct(t, scope, inventory.NewProduct{Name: "Payments", Identifiers: *ids("asset_id", "AS-1"), Fields: vals("note", "p")})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 520 {
		p := w.project(t, scope, uuid.Nil, fmt.Sprintf("p%d", i))
		c := inventory.FactsChange{Product: &prod.ID, Tags: &[]string{"web"}, Description: ptr("a project"), Fields: vals("note", "x")}
		if i < 3 {
			c.Identifiers = ids("asset_id", fmt.Sprintf("AS-1%d", i+10))
		}
		if _, err = w.updateProject(t, scope, p.ID, 0, c); err != nil {
			t.Fatal(err)
		}
		if i < 3 {
			if err = w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, p.ID) }); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func (w *world) setLevelNamesIn(t *testing.T, scope tenancy.Scope) error {
	t.Helper()
	return w.setLevelNames(t, scope, inventory.LevelName{Level: "product", Singular: "Application", Plural: "Applications"})
}

// snapshot counts what an Organization holds of each kind of row of the module, read through the module's own reads.
func (w *world) snapshot(t *testing.T, scope tenancy.Scope) map[string]int {
	t.Helper()
	out := map[string]int{}
	err := w.as(t, alice, scope, true, func(ctx context.Context, u *work.Unit) error {
		products, err := w.r.ListProducts(ctx, u, "", "", 100)
		if err != nil {
			return err
		}
		out["products"] = len(products)
		for _, p := range products {
			out["identifiers"] += len(p.Identifiers)
			out["values"] += len(p.Fields)
		}
		schemes, err := w.r.ListSchemes(ctx, u, "", "", 100)
		if err != nil {
			return err
		}
		out["schemes"] = len(schemes)
		defs, err := w.r.ListFields(ctx, u, "", "", "", "", 100)
		if err != nil {
			return err
		}
		out["field definitions"] = len(defs)
		names, err := w.r.LevelNames(ctx, u)
		if err != nil {
			return err
		}
		for _, n := range names {
			if !n.Default {
				out["level names"]++
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range w.walkRows(t, scope, inventory.ProjectQuery{Limit: 1001}) {
		out["projects"]++
		f := p.View.Facts
		out["facts"] += int(min(f.Version, 1))
		out["tags"] += len(f.Tags)
		out["identifiers"] += len(p.View.Identifiers)
		out["values"] += len(p.View.Fields)
		if p.View.Starred {
			out["stars"]++
		}
	}
	found, err := w.list(t, alice, scope, inventory.ProjectQuery{Q: "project", Limit: 1001})
	if err != nil {
		t.Fatal(err)
	}
	out["words"] = len(found)
	return out
}

// walkRows pages through a whole list of an Organization and returns every row.
func (w *world) walkRows(t *testing.T, scope tenancy.Scope, q inventory.ProjectQuery) []inventory.ProjectRow {
	t.Helper()
	var out []inventory.ProjectRow
	for {
		got, err := w.list(t, alice, scope, q)
		if err != nil {
			t.Fatal(err)
		}
		page := got[:min(len(got), q.Limit-1)]
		out = append(out, page...)
		if len(got) < q.Limit {
			return out
		}
		q.AfterPath = page[len(page)-1].Cursor[0]
	}
}

// The deletion of an Organization leaves another Organization's rows of every kind as they were. What the deleted one held is not read
// here: no door a module's test may use reads an Organization that is being deleted or is deleted, and the kernel's sweep, which
// visits every table of the catalogue, is held to its own test.
func TestTheDeletionOfAnOrganizationLeavesAnothersRowsOfEveryKind(t *testing.T) {
	w := newWorld(t)
	w.fill(t, w.a)
	w.fill(t, w.b)
	kept := w.snapshot(t, w.b)
	for _, kind := range []string{"products", "schemes", "field definitions", "level names", "projects", "facts", "tags", "identifiers", "values", "stars", "words"} {
		if kept[kind] == 0 {
			t.Errorf("the test put no %s in the Organization that stays: %v", kind, kept)
		}
	}
	wall.DeleteOrganization(t, w.settings, w.a, 60)
	if after := w.snapshot(t, w.b); !maps.Equal(after, kept) {
		t.Errorf("another Organization's rows after the deletion: %v, want %v", after, kept)
	}
}

// erasers names the statement of the module that removes each table's rows for the participant.
var erasers = map[string]string{
	"field_definitions": "EraseFieldDefinitions", "field_values": "EraseFieldValues", "identifier_schemes": "EraseSchemes", "identifiers": "EraseIdentifiers",
	"level_names": "EraseLevelNames", "products": "EraseProducts", "project_facts": "EraseFacts", "project_tags": "EraseTags", "search_terms": "EraseTerms",
	"stars": "EraseStars",
}

// Every table in the catalogue has an eraser, and the part of the module in the deletion of an Organization calls each eraser: a table
// added to the module and forgotten there fails here, though the kernel's sweep would take its rows in the end.
func TestTheModulesPartInDeletionCallsAnEraserForEveryTable(t *testing.T) {
	w := newWorld(t)
	all, err := w.settings.Tables(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, tb := range all {
		if tb.Schema == inventory.Name && erasers[tb.Name] == "" {
			t.Errorf("table %s has no eraser", tb.Name)
		}
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "inventory.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	called := map[string]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && strings.HasPrefix(sel.Sel.Name, "Erase") {
			called[sel.Sel.Name] = true
		}
		return true
	})
	for _, table := range slices.Sorted(maps.Keys(erasers)) {
		if !called[erasers[table]] {
			t.Errorf("the part in deletion never calls %s, so the rows of %s wait for the kernel's sweep", erasers[table], table)
		}
	}
}

// Each eraser deletes from the table it is mapped to: a statement copied for another table and left naming the first would pass the
// test above and leave its own table's rows to the kernel's sweep.
func TestEachEraserDeletesFromTheTableItIsMappedTo(t *testing.T) {
	dir := os.DirFS("queries")
	files, err := fs.Glob(dir, "*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("the queries: %v %v", files, err)
	}
	statements := map[string]string{}
	for _, f := range files {
		raw, rerr := fs.ReadFile(dir, f)
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, block := range strings.Split(string(raw), "-- name: ")[1:] {
			name, body, _ := strings.Cut(block, " ")
			statements[name] = body
		}
	}
	for table, eraser := range erasers {
		body, ok := statements[eraser]
		if !ok {
			t.Errorf("no statement named %s for %s", eraser, table)
			continue
		}
		deletes := regexp.MustCompile(`(?s)\bDELETE\s+FROM\s+inventory\.(\w+)\b`).FindAllStringSubmatch(body, -1)
		if len(deletes) != 1 || deletes[0][1] != table {
			t.Errorf("%s deletes from %v, not from %s", eraser, deletes, table)
		}
		// The rows it takes are the Organization's alone, and a batch.
		if !strings.Contains(body, "org_id = @org_id") || !strings.Contains(body, "LIMIT @batch") {
			t.Errorf("%s does not hold itself to one Organization and a batch", eraser)
		}
	}
}
