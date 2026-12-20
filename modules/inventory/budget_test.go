package inventory_test

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

// fillDisjoint makes a tree of about eight thousand Projects in which a Product and a tag share a handful of Projects though each
// holds thousands, and three words are each on a third of the Projects and together on a handful: the lists whose filters meet
// in almost nothing. It returns the Product that holds the Projects that have no tag and the ones that have both.
func fillDisjoint(t *testing.T, w *world) inventory.Product {
	t.Helper()
	a, b := w.mustProduct(t, w.a, "Alpha"), w.mustProduct(t, w.a, "Beta")
	words := []string{"xa", "xb", "xc"}
	fillWith(t, w, 80, 100, func(n, _ int) seeded {
		s := seeded{product: &a.ID, terms: []string{words[n%3]}}
		if n%2 == 1 {
			s.product, s.tags = &b.ID, []string{"web"}
		}
		if n%1000 == 500 {
			s.product, s.tags = &a.ID, []string{"web"} // in the Product and with the tag
		}
		if n%1500 == 10 {
			s.terms = words // all three words
		}
		return s
	})
	return a
}

// intersect returns the paths every list has, in order.
func intersect(lists ...[]string) []string {
	out := slices.Clone(lists[0])
	for _, l := range lists[1:] {
		out = slices.DeleteFunc(out, func(p string) bool { return !slices.Contains(l, p) })
	}
	return out
}

// A list whose filters together select few Projects or none looks at no more entries than its budget, however many the index it walks
// holds: a Product with thousands of Projects and a tag with thousands, none in common but a handful, and three words each on a
// third of the Projects and together on a handful. The page that the budget cuts short says where to go on; going on from each
// finds every match exactly once, whatever the budget and the size of the page.
func TestAListWhoseFiltersShareFewProjectsLooksAtNoMoreThanItsBudget(t *testing.T) {
	w := newWorld(t)
	a := fillDisjoint(t, w)
	org := w.a.Organization().ID()
	const budget = 2000
	// The entries of the index walked are at most the budget; a probe that misses reads nothing, and one that goes by the rows of the
	// Project reads the one row each Project has in this fixture, so the words may read as many rows again. Without the budget the
	// Product's walk reads all its four thousand entries and the words' walk twice its three thousand.
	for name, c := range map[string]struct {
		v    listByLiterals
		most int64
	}{
		"a Product and a tag with few Projects in common": {listByLiterals{driver: "product", product: uuidArg(a.ID), tag: "web"}, budget},
		"three words with few Projects in common":         {listByLiterals{driver: "term", term1: "xa", term2: "xb", term3: "xc"}, 2*budget + 20},
	} {
		plan := testlib.ExplainGenericBound(t, w.appURL, org.String(), scaleQueries, "listBy", listByArgs(org, c.v)...)
		t.Logf("%-50s rows read %d, thrown away %d", name, plan.Read, plan.Discarded)
		if plan.Read > c.most || len(plan.SeqScans) != 0 {
			t.Errorf("%s reads %d rows (scans from beginning to end: %v), more than the %d the budget of %d allows", name, plan.Read, plan.SeqScans, c.most, budget)
		}
	}
	web, inA := w.walk(t, inventory.ProjectQuery{Tag: "web", Limit: 1001}), w.walk(t, inventory.ProjectQuery{Product: a.ID, Limit: 1001})
	xa, xb, xc := w.walk(t, inventory.ProjectQuery{Q: "xa", Limit: 1001}), w.walk(t, inventory.ProjectQuery{Q: "xb", Limit: 1001}), w.walk(t, inventory.ProjectQuery{Q: "xc", Limit: 1001})
	for name, c := range map[string]struct {
		query inventory.ProjectQuery
		want  []string
	}{
		"a Product and a tag": {inventory.ProjectQuery{Product: a.ID, Tag: "web"}, intersect(inA, web)},
		"three words":         {inventory.ProjectQuery{Q: "xa xb xc"}, intersect(xa, xb, xc)},
	} {
		if len(c.want) < 5 || len(inA) < 3000 || len(web) < 3000 {
			t.Fatalf("%s: the fixture has %d matches of %d in the Product and %d with the tag", name, len(c.want), len(inA), len(web))
		}
		for _, setting := range []string{"", "300"} {
			if setting != "" {
				if err := w.cellSetting(t, w.a, inventory.SettingMaxScan, setting); err != nil {
					t.Fatal(err)
				}
			}
			for _, size := range []int{10, 3} {
				q := c.query
				q.Limit = size + 1
				rows, partials := w.walkPages(t, w.a, q)
				if got := paths(rows); !slices.Equal(got, c.want) {
					t.Errorf("%s, budget %q, pages of %d: %d found, want %d: %v", name, setting, size, len(got), len(c.want), got)
				}
				if least := map[string]int{"": 1, "300": 5}[setting]; partials < least && (setting != "" || size == 10) {
					t.Errorf("%s, budget %q, pages of %d: %d short pages, want at least %d: the budget cut nothing", name, setting, size, partials, least)
				}
			}
		}
		if err := w.cellSetting(t, w.a, inventory.SettingMaxScan, "2000"); err != nil {
			t.Fatal(err)
		}
		first, err := w.page(t, alice, w.a, inventory.ProjectQuery{Product: c.query.Product, Tag: c.query.Tag, Q: c.query.Q, Limit: 11})
		if err != nil || len(first.Rows) >= 11 || len(first.Resume) != 2 {
			t.Errorf("%s: the first page holds %d rows and resumes at %v (%v), want a short page that says where to go on", name, len(first.Rows), first.Resume, err)
		}
	}
}

// The route says a page is short because of the budget: partial is true and the cursor is there though the page holds fewer rows than
// asked for, even none, and following the cursors to the end finds every match once.
func TestTheRouteGivesACursorWithAShortPageWhenTheBudgetRanOut(t *testing.T) {
	s := newServer(t)
	a, b := s.w.mustProduct(t, s.acme, "Alpha"), s.w.mustProduct(t, s.acme, "Beta")
	fillWith(t, s.w, 3, 100, func(n, _ int) seeded {
		switch {
		case n == 250:
			return seeded{product: &a.ID, tags: []string{"web"}} // the one Project in the Product and with the tag
		case n%2 == 0:
			return seeded{product: &a.ID}
		}
		return seeded{product: &b.ID, tags: []string{"web"}}
	})
	if err := s.w.cellSetting(t, s.acme, inventory.SettingMaxScan, "100"); err != nil {
		t.Fatal(err)
	}
	// The Product and the tag each hold about a hundred and fifty Projects and share one, far into either: the first page looks at as
	// many entries as the budget allows, finds none, and says where to go on.
	empty := s.owner(t, "GET", "/projects?product="+a.ID.String()+"&tag=web&limit=5", "")
	if empty.status != 200 || len(items(empty.body)) != 0 || empty.body["partial"] != true || field(empty.body, "next_cursor") == "" {
		t.Fatalf("a page that found nothing in its budget: %d %v", empty.status, empty.body)
	}
	var found int
	path := "/projects?product=" + a.ID.String() + "&tag=web&limit=5"
	for range 1000 {
		got := s.owner(t, "GET", path, "")
		if got.status != 200 {
			t.Fatalf("%s: %d %v", path, got.status, got.body)
		}
		found += len(items(got.body))
		next := field(got.body, "next_cursor")
		if next == "" {
			if got.body["partial"] != false {
				t.Errorf("the last page says it is partial: %v", got.body)
			}
			break
		}
		path = "/projects?product=" + a.ID.String() + "&tag=web&limit=5&cursor=" + next
	}
	if found != 1 {
		t.Errorf("following the cursors found %d Projects, want the one in the Product with the tag", found)
	}
}

// A words job that failed past its attempts, or was lost, does not leave the words pending for good: the sweep, queued with the
// rename and again by itself while any Product is pending, queues a Product again that made no progress for long enough, and not
// before; when nothing is pending it ends.
func TestTheSweepQueuesAStoppedWordsJobAgainAndEndsWhenNothingIsPending(t *testing.T) {
	w := newWorld(t)
	queue := &jobQueue{}
	w.r.UseJobs(queue)
	_, product, _ := fillScaleOf(t, w, 2, 30)
	if _, err := w.changeProduct(t, w.a, product, inventory.ProductChange{Name: ptr("Alpha Platform")}); err != nil || queue.size() != 1 || queue.sweeps != 1 {
		t.Fatalf("the rename queued %d jobs and %d sweeps: %v", queue.size(), queue.sweeps, err)
	}
	queue.take() // the job fails past its attempts and is parked: nothing will run it
	sweep := func() {
		t.Helper()
		if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.SweepWords(ctx, u, nil) }); err != nil {
			t.Fatal(err)
		}
	}
	sweep()
	if queue.size() != 0 || queue.sweeps != 2 || !w.mustProductBySlug(t, product.Slug).WordsPending {
		t.Errorf("a sweep of a job that made progress a moment ago: %d jobs, %d sweeps", queue.size(), queue.sweeps)
	}
	w.r.UseStale(0)
	sweep()
	if queue.size() != 1 || queue.sweeps != 3 || !slices.Contains(w.kinds(), string(inventory.KindProductWordsRequeued)) {
		t.Fatalf("a sweep of a job that stopped: %d jobs, %d sweeps, entries %v", queue.size(), queue.sweeps, w.kinds())
	}
	w.drain(t, queue)
	if p := w.mustProductBySlug(t, product.Slug); p.WordsPending {
		t.Error("the words are still pending after the sweep's job ran")
	}
	if got, want := len(w.walk(t, inventory.ProjectQuery{Q: "alpha", Limit: 101})), len(w.walk(t, inventory.ProjectQuery{Product: product.ID, Limit: 101})); got != want || want <= 50 {
		t.Errorf("the new name finds %d of %d Projects", got, want)
	}
	sweep()
	if queue.size() != 0 || queue.sweeps != 3 {
		t.Errorf("a sweep with nothing pending queued %d jobs and %d sweeps in all", queue.size(), queue.sweeps)
	}
}

// A rename and a batch of the words job never interleave: a rename that comes while a batch runs waits for it, and a batch that comes
// while a rename is uncommitted waits for the rename and then, finding the count of renames moved, does nothing.
func TestARenameAndABatchOfTheWordsJobDoNotInterleave(t *testing.T) {
	w := newWorld(t)
	queue := &jobQueue{}
	w.r.UseJobs(queue)
	_, product, _ := fillScaleOf(t, w, 2, 30)
	renamed, err := w.changeProduct(t, w.a, product, inventory.ProductChange{Name: ptr("Alpha Platform")})
	if err != nil || queue.size() != 1 {
		t.Fatalf("the first rename: %v, %d jobs", err, queue.size())
	}
	first := queue.take()

	// A batch has read the name and not yet committed: the rename waits for it.
	second := make(chan error, 1)
	if err = w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if rerr := w.r.RewriteWords(ctx, u, first); rerr != nil {
			return rerr
		}
		go func() {
			_, cerr := w.changeProduct(t, w.a, renamed, inventory.ProductChange{Name: ptr("Beta Platform")})
			second <- cerr
		}()
		return waitsFor(t, second, "a rename while a batch has not committed")
	}); err != nil {
		t.Fatal(err)
	}
	if err = <-second; err != nil {
		t.Fatalf("the rename after the batch: %v", err)
	}
	if queue.size() != 2 { // the batch that follows the first, and the job of the second rename
		t.Fatalf("%d jobs queued", queue.size())
	}
	queue.take()
	older := queue.take()

	// A rename has not committed: a batch of the first rename's job waits for it, and then does nothing.
	third := make(chan error, 1)
	cur := w.mustProductBySlug(t, product.Slug)
	if err = w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, uerr := w.r.UpdateProduct(ctx, u, cur.ID, cur.Version, inventory.ProductChange{Name: ptr("Gamma Platform")}); uerr != nil {
			return uerr
		}
		go func() {
			third <- w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.RewriteWords(ctx, u, older) })
		}()
		return waitsFor(t, third, "a batch while a rename has not committed")
	}); err != nil {
		t.Fatal(err)
	}
	if err = <-third; err != nil {
		t.Fatalf("the batch after the rename: %v", err)
	}
	if got := len(w.walk(t, inventory.ProjectQuery{Q: "beta", Limit: 101})); got != 0 {
		t.Errorf("a batch of an older rename wrote the words of the name that was replaced before it ran: %d Projects", got)
	}
}

// waitsFor fails the test when the work that reports on done finishes while the caller still holds its transaction open.
func waitsFor(t *testing.T, done <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-done:
		return fmt.Errorf("%s did not wait: %v", what, err)
	case <-time.After(700 * time.Millisecond):
		return nil
	}
}

// A Product with as many Projects as the bound is renamed in the unit of the rename, and one with a Project more goes to the job.
func TestTheBoundOfTheRenameInTheUnitIsFiftyProjects(t *testing.T) {
	w := newWorld(t)
	queue := &jobQueue{}
	w.r.UseJobs(queue)
	x, y := w.mustProduct(t, w.a, "Exact"), w.mustProduct(t, w.a, "Over")
	fillWith(t, w, 1, 110, func(n, _ int) seeded {
		switch {
		case n < 50:
			return seeded{product: &x.ID}
		case n < 101:
			return seeded{product: &y.ID}
		}
		return seeded{}
	})
	exact, err := w.changeProduct(t, w.a, x, inventory.ProductChange{Name: ptr("Exact Renamed")})
	if err != nil || exact.WordsPending || queue.size() != 0 {
		t.Errorf("50 Projects: pending %v, %d jobs, %v", exact.WordsPending, queue.size(), err)
	}
	over, err := w.changeProduct(t, w.a, y, inventory.ProductChange{Name: ptr("Over Renamed")})
	if err != nil || !over.WordsPending || queue.size() != 1 {
		t.Errorf("51 Projects: pending %v, %d jobs, %v", over.WordsPending, queue.size(), err)
	}
}

// The count of Projects an identifier selects is of the Projects that carry it, not of the Products that carry the same value: a
// filter by an identifier that one Project has and three Products have walks the identifier, not the tag that three Projects have.
func TestTheSizeOfAnIdentifierFilterCountsOnlyProjects(t *testing.T) {
	w := newWorld(t)
	scheme := w.mustScheme(t, w.a, inventory.NewScheme{Key: "team", Label: "Team", Pattern: "[a-z]+", Levels: []string{"product", "project"}})
	for i := range 3 {
		if _, err := w.newProduct(t, w.a, inventory.NewProduct{Name: fmt.Sprintf("Product %d", i), Identifiers: []inventory.Identifier{{Scheme: scheme.Key, Value: "red"}}}); err != nil {
			t.Fatal(err)
		}
	}
	var ids []uuid.UUID
	for i := range 3 {
		p := w.project(t, w.a, uuid.Nil, fmt.Sprintf("service-%d", i))
		change := inventory.FactsChange{Tags: &[]string{"web"}}
		if i == 0 {
			change.Identifiers = &[]inventory.Identifier{{Scheme: scheme.Key, Value: "red"}}
		}
		if _, err := w.updateProject(t, w.a, p.ID, 0, change); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	var kind string
	query := inventory.ProjectQuery{Identifier: &inventory.Identifier{Scheme: scheme.Key, Value: "red"}, Tag: "web"}
	if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		kind, _, err = w.r.ChosenIndex(ctx, u, query)
		return err
	}); err != nil || kind != "identifier" {
		t.Errorf("the index walked: %q %v, want the identifier's (one Project) and not the tag's (three)", kind, err)
	}
	if got := w.walk(t, withLimit(query, 11)); len(got) != 1 {
		t.Errorf("the Projects with the identifier and the tag: %d of %d", len(got), len(ids))
	}
}

func withLimit(q inventory.ProjectQuery, n int) inventory.ProjectQuery {
	q.Limit = n
	return q
}
