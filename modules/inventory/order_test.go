package inventory_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

// rename and remove change the kernel's Project behind the module's back, as another module's work would.
func (w *world) rename(t *testing.T, scope tenancy.Scope, id uuid.UUID, name string) {
	t.Helper()
	ctx := actortest.User(t.Context(), alice, uuid.New())
	if err := w.rec.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Update(ctx, tx, scope, id, projects.Change{Name: &name}, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (w *world) remove(t *testing.T, scope tenancy.Scope, id uuid.UUID) {
	t.Helper()
	ctx := actortest.User(t.Context(), alice, uuid.New())
	if err := w.rec.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Delete(ctx, tx, scope, id, false, nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// walkAll pages through a whole list the way a client does, a page of the size given, and returns the paths of the Projects shown and
// the ids of every row the pages held, so a test can tell a row skipped from a row listed twice.
func (w *world) walkAll(t *testing.T, q inventory.ProjectQuery, page int) (shown []string, ids []uuid.UUID) {
	t.Helper()
	q.Limit = page + 1
	for range 100 {
		got, err := w.list(t, alice, w.a, q)
		if err != nil {
			t.Fatal(err)
		}
		more := len(got) > page
		got = got[:min(len(got), page)]
		for _, r := range got {
			ids = append(ids, r.ID)
			if r.View != nil {
				shown = append(shown, r.View.Project.Path)
			}
		}
		if !more {
			return shown, ids
		}
		last := got[len(got)-1]
		q.AfterPath, q.AfterID = last.Cursor[0], uuid.Nil
		if len(last.Cursor) == 2 {
			q.AfterID = uuid.MustParse(last.Cursor[1])
		}
	}
	t.Fatal("the list did not end")
	return nil, nil
}

// Pages of one and of two never skip or repeat a Project, in any kind of list, for paths whose order depends on how a dash is
// compared: by bytes "a-c" comes before "ab" and "ad". Every copy of a path is bytea, as the kernel's is, so no collation of the
// database orders them otherwise.
func TestPagesOfEveryKindOfListNeitherSkipNorRepeatByteOrder(t *testing.T) {
	w := newWorld(t)
	prod := w.mustProduct(t, w.a, "Pages")
	for _, name := range []string{"ab", "a-c", "ad"} {
		p := w.project(t, w.a, uuid.Nil, name)
		if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Product: &prod.ID, Tags: &[]string{"web"}, Description: ptr("shared words"), Owner: &alice}); err != nil {
			t.Fatal(err)
		}
		if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.Star(ctx, u, p.ID) }); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"a-c", "ab", "ad"}
	for name, q := range map[string]inventory.ProjectQuery{
		"a tag":               {Tag: "web"},
		"a Product":           {Product: prod.ID},
		"an owner":            {Mine: true},
		"stars":               {Starred: true},
		"a word":              {Q: "shared"},
		"two words":           {Q: "shared words"},
		"the start of a word": {Q: "sha"},
		"a word and a tag":    {Q: "shared", Tag: "web"},
		"the Product's name":  {Q: "pages"},
	} {
		for _, page := range []int{1, 2, 3} {
			shown, ids := w.walkAll(t, q, page)
			if !slices.Equal(shown, want) || len(ids) != 3 {
				t.Errorf("%s in pages of %d: %v (%d rows), want %v", name, page, shown, len(ids), want)
			}
		}
	}
	// The list with no filter is the kernel's own order, the default Project last.
	if shown, _ := w.walkAll(t, inventory.ProjectQuery{}, 1); !slices.Equal(shown, []string{"a-c", "ab", "ad", "default"}) {
		t.Errorf("no filter: %v", shown)
	}
}

// A search by itself puts the places of the words and the paths that start with the word in one order, and a page after a row never
// repeats or skips the next, even when a Project is found both ways; the cursor of each row holds the path and the id.
func TestSearchCursorsHoldThePathAndTheId(t *testing.T) {
	w := newWorld(t)
	var ids []uuid.UUID
	for _, name := range []string{"api-a", "api-b", "api-c", "other"} {
		p := w.project(t, w.a, uuid.Nil, name)
		ids = append(ids, p.ID)
	}
	if _, err := w.updateProject(t, w.a, ids[3], 0, inventory.FactsChange{Description: ptr("the api of others")}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.updateProject(t, w.a, ids[0], 0, inventory.FactsChange{Description: ptr("an api")}); err != nil {
		t.Fatal(err)
	}
	rows, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: "api", Limit: 10})
	if err != nil || len(rows) != 4 {
		t.Fatalf("api: %d %v", len(rows), err)
	}
	for _, r := range rows {
		if len(r.Cursor) != 2 || r.Cursor[1] != r.ID.String() {
			t.Errorf("the cursor of %s is %v, not its path and its id", r.View.Project.Path, r.Cursor)
		}
	}
	for _, page := range []int{1, 2, 3} {
		shown, got := w.walkAll(t, inventory.ProjectQuery{Q: "api"}, page)
		if !slices.Equal(shown, []string{"api-a", "api-b", "api-c", "other"}) || len(got) != 4 {
			t.Errorf("pages of %d: %v", page, shown)
		}
	}
}

// A word that is one character or longer than forty, a text with no letter or digit and a fourth word are refused with a reason,
// never listed in part: a search for "x" does not list everything.
func TestASearchRefusesWhatItCannotFindByInsteadOfListingEverything(t *testing.T) {
	w := newWorld(t)
	w.project(t, w.a, uuid.Nil, "checkout")
	long := strings.Repeat("a", 41)
	for _, q := range []string{"x", "check x", "---", "/", long, "one two three four", "é"} {
		if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: q}); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("the search %q: %v", q, err)
		}
	}
	for _, q := range []string{"", "   "} {
		if got, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: q}); err != nil || len(got) == 0 {
			t.Errorf("no search %q lists everything: %d %v", q, len(got), err)
		}
	}
	for _, q := range []string{"ch", strings.Repeat("a", 40), "check-out", "Check Out"} {
		if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: q}); err != nil {
			t.Errorf("the search %q: %v", q, err)
		}
	}
	if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Limit: 5001}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a page of 5001 rows: %v", err)
	}
}

// A Project is found by the start of any of its words, from two characters, by every kind of text it has; a word longer than twenty is
// found by itself and by its first twenty characters.
func TestAProjectIsFoundByTheStartOfItsWords(t *testing.T) {
	w := newWorld(t)
	p := w.project(t, w.a, uuid.Nil, "checkout")
	long := "internationalizationsupport" // 27 characters
	if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Description: ptr("Takes payments. " + long), SupportGroup: ptr("night-watch"), Tags: &[]string{"pci-scope"}}); err != nil {
		t.Fatal(err)
	}
	found := func(q string) bool {
		t.Helper()
		got, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: q, Limit: 10})
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		return len(got) == 1
	}
	for _, q := range []string{"ch", "chec", "checkout", "pa", "payment", "payments", "ni", "night", "watch", "pci", "scope", "sc", long, long[:20], long[:18], "chec pay", "NIGHT Watch"} {
		if !found(q) {
			t.Errorf("%q does not find the Project", q)
		}
	}
	for _, q := range []string{"checkouts", "pay-ments", long[:22], "xx", "night day"} {
		if found(q) {
			t.Errorf("%q finds the Project", q)
		}
	}
	// Text in a script that is not the ASCII letters and digits has no words yet.
	if _, err := w.updateProject(t, w.a, p.ID, 1, inventory.FactsChange{Description: ptr("支付服务")}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: "支付"}); !errors.Is(err, inventory.ErrInvalid) {
		t.Errorf("a word of another script is refused, not matched: %v", err)
	}
}

// The words and their prefixes a Project has stay within the bound, whole words first, whatever the text.
func TestTheTermsOfAProjectAreBoundedAndWholeWordsComeFirst(t *testing.T) {
	var words []string
	for i := range 90 {
		words = append(words, fmt.Sprintf("%c%cxxxxxxxxx", rune('a'+i/26), rune('a'+i%26))) // 11 characters, none with another's start, 90 in 1000 characters
	}
	terms := inventory.TermsOf("path", strings.Join(words, " "))
	if len(terms) != inventory.TermsBound {
		t.Fatalf("%d terms, want the bound %d", len(terms), inventory.TermsBound)
	}
	for _, word := range words {
		if !slices.Contains(terms, word) {
			t.Errorf("the whole word %s is not among the terms", word)
		}
	}
	if !slices.Contains(terms, "aa") || !slices.Contains(terms, "pa") || slices.Contains(terms, "p") {
		t.Errorf("the shortest prefixes: %v", terms[:10])
	}
	seen := map[string]bool{}
	for _, term := range terms {
		if seen[term] || len(term) < 2 || len(term) > 40 {
			t.Errorf("the term %q is repeated or outside two to forty characters", term)
		}
		seen[term] = true
	}
	if got := inventory.WordsOf("A b CD ef-gh_ij", strings.Repeat("z", 41), strings.Repeat("y", 40)); !slices.Equal(got, []string{"cd", "ef", "gh", "ij", strings.Repeat("y", 40)}) {
		t.Errorf("words: %v", got)
	}
}

// The name of the Product is a word of each of its Projects: renaming it, or moving a Project to another Product, moves the words.
func TestTheNameOfTheProductIsAWordOfItsProjects(t *testing.T) {
	w := newWorld(t)
	pay := w.mustProduct(t, w.a, "Payments Platform")
	other := w.mustProduct(t, w.a, "Lending")
	a, b := w.project(t, w.a, uuid.Nil, "checkout"), w.project(t, w.a, uuid.Nil, "ledger")
	for _, p := range []string{a.ID.String(), b.ID.String()} {
		if _, err := w.updateProject(t, w.a, uuid.MustParse(p), 0, inventory.FactsChange{Product: &pay.ID}); err != nil {
			t.Fatal(err)
		}
	}
	count := func(q string) int {
		t.Helper()
		got, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: q, Limit: 10})
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		return len(got)
	}
	if count("platform") != 2 || count("plat") != 2 || count("lending") != 0 {
		t.Fatalf("by the Product's name: platform %d, lending %d", count("platform"), count("lending"))
	}
	// A Project that changes Product has the words of the new one.
	v := w.mustRead(t, alice, b.ID)
	if _, err := w.updateProject(t, w.a, b.ID, v.Facts.Version, inventory.FactsChange{Product: &other.ID}); err != nil {
		t.Fatal(err)
	}
	if count("platform") != 1 || count("lending") != 1 {
		t.Errorf("after moving a Project: platform %d, lending %d", count("platform"), count("lending"))
	}
	// A rename of the Product moves the words of every Project of it, and the path kept beside each.
	w.rename(t, w.a, a.ID, "checkout2")
	renamed, err := w.changeProduct(t, w.a, pay, inventory.ProductChange{Name: ptr("Billing Core")})
	if err != nil {
		t.Fatal(err)
	}
	if count("platform") != 0 || count("billing") != 1 || count("checkout2") != 1 {
		t.Errorf("after the rename: platform %d, billing %d, the new path %d", count("platform"), count("billing"), count("checkout2"))
	}
	if _, err = w.changeProduct(t, w.a, renamed, inventory.ProductChange{Description: ptr("a change that is not a rename")}); err != nil {
		t.Errorf("a change that is not a rename: %v", err)
	}
}

// A Product with more Projects than a rename rewrites the words of is not renamed, and nothing of it changes.
func TestAProductWithTooManyProjectsIsNotRenamedYet(t *testing.T) {
	w := newWorld(t)
	_, product, rare := fillScale(t, w)
	if _, err := w.changeProduct(t, w.a, product, inventory.ProductChange{Name: ptr("Renamed")}); !errors.Is(err, inventory.ErrLimit) {
		t.Fatalf("the rename of a Product of ten thousand Projects: %v", err)
	}
	renamed, err := w.changeProduct(t, w.a, rare, inventory.ProductChange{Name: ptr("Zebra Unit")})
	if err != nil || renamed.Name != "Zebra Unit" {
		t.Fatalf("the rename of a Product of twelve Projects: %+v %v", renamed, err)
	}
	if got := w.walk(t, inventory.ProjectQuery{Q: "zebra", Limit: 101}); len(got) != scaleRareProduct {
		t.Errorf("the words of its Projects: %d, want %d", len(got), scaleRareProduct)
	}
}

// A Project renamed or deleted in the kernel is shown as the kernel has it now: its current path, never twice on a page, and no
// longer when it is gone; the order and the words are the copies' until its facts are written again.
func TestTheListShowsWhatTheKernelHasNowWhenACopyIsStale(t *testing.T) {
	w := newWorld(t)
	var ids []uuid.UUID
	for _, name := range []string{"alpha", "bravo", "charlie"} {
		p := w.project(t, w.a, uuid.Nil, name)
		ids = append(ids, p.ID)
		if _, err := w.updateProject(t, w.a, p.ID, 0, inventory.FactsChange{Tags: &[]string{"web"}, Description: ptr("shared")}); err != nil {
			t.Fatal(err)
		}
	}
	w.rename(t, w.a, ids[1], "zulu")
	w.remove(t, w.a, ids[2])
	for name, q := range map[string]inventory.ProjectQuery{"a tag": {Tag: "web"}, "a word": {Q: "shared"}} {
		for _, page := range []int{1, 2, 5} {
			shown, got := w.walkAll(t, q, page)
			slices.Sort(shown)
			if !slices.Equal(shown, []string{"alpha", "zulu"}) {
				t.Errorf("%s in pages of %d shows %v: the current path of the renamed Project and none of the deleted one", name, page, shown)
			}
			if set := map[uuid.UUID]bool{}; func() bool {
				for _, id := range got {
					set[id] = true
				}
				return len(set) != len(got)
			}() {
				t.Errorf("%s in pages of %d lists a Project twice: %v", name, page, got)
			}
		}
	}
	// A page the deleted Project falls on is not short: the row is kept so the page ends where the index ended, and not shown.
	rows, err := w.list(t, alice, w.a, inventory.ProjectQuery{Tag: "web", Limit: 10})
	if err != nil || len(rows) != 3 {
		t.Fatalf("the rows: %d %v", len(rows), err)
	}
	gone := 0
	for _, r := range rows {
		if r.View == nil {
			gone++
		}
	}
	if gone != 1 {
		t.Errorf("%d rows with no Project, want the one deleted", gone)
	}
	// A Project renamed is found by its new path as a start of a path, which the kernel answers, before its facts are written again.
	if got, err := w.list(t, alice, w.a, inventory.ProjectQuery{Q: "zulu", Limit: 10}); err != nil || len(got) != 1 {
		t.Errorf("the kernel's prefix finds the Project by its new path: %d %v", len(got), err)
	}
}
