package inventory_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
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

// jobQueue keeps the jobs the module adds, as the kernel's queue would hold them until they are run.
type jobQueue struct {
	mu   sync.Mutex
	jobs [][]byte
}

func (q *jobQueue) EnqueueFor(_ context.Context, _ *work.Unit, kind string, payload any, _ ...jobs.Option) (jobs.JobID, error) {
	raw, err := json.Marshal(payload)
	if err != nil || kind != inventory.KindProductWords {
		return jobs.JobID{}, fmt.Errorf("the job %q: %w", kind, err)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.jobs = append(q.jobs, raw)
	return jobs.JobID{}, nil
}

// take removes and returns the oldest job, nil when there is none.
func (q *jobQueue) take() []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 {
		return nil
	}
	first := q.jobs[0]
	q.jobs = q.jobs[1:]
	return first
}

// peek returns the oldest job and leaves it queued.
func (q *jobQueue) peek() []byte {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.jobs) == 0 {
		return nil
	}
	return q.jobs[0]
}

func (q *jobQueue) size() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.jobs)
}

// dropRepeats removes the jobs that repeat an earlier one.
func (q *jobQueue) dropRepeats() {
	q.mu.Lock()
	defer q.mu.Unlock()
	var kept [][]byte
	for _, j := range q.jobs {
		if !slices.ContainsFunc(kept, func(k []byte) bool { return string(k) == string(j) }) {
			kept = append(kept, j)
		}
	}
	q.jobs = kept
}

// runJob runs one job in a unit of the module, as the queue would.
func (w *world) runJob(t *testing.T, payload []byte) {
	t.Helper()
	if err := w.as(t, alice, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.RewriteWords(ctx, u, payload) }); err != nil {
		t.Fatal(err)
	}
}

// A Product with more Projects than one unit rewrites is renamed at once, and a job rewrites the words of its Projects in batches of
// 500 while words_pending says so; a job run twice, or left from an older rename, does no harm, and when the jobs are done the words
// of the old name are gone and those of the new one are there for every Project.
func TestAProductWithManyProjectsIsRenamedAtOnceAndItsWordsFollowInBatches(t *testing.T) {
	w := newWorld(t)
	queue := &jobQueue{}
	w.r.UseJobs(queue)
	_, product, _ := fillScaleOf(t, w, 12, 100)
	every := len(w.walk(t, inventory.ProjectQuery{Product: product.ID, Limit: 501}))
	if every < 1100 {
		t.Fatalf("the Product has %d Projects, want more than a thousand", every)
	}
	renamed, err := w.changeProduct(t, w.a, product, inventory.ProductChange{Name: ptr("Alpha Platform")})
	if err != nil || renamed.Name != "Alpha Platform" || !renamed.WordsPending {
		t.Fatalf("the rename: %+v %v", renamed, err)
	}
	if got := len(w.walk(t, inventory.ProjectQuery{Q: "alpha", Limit: 501})); got != 0 {
		t.Errorf("before the job, the new name finds %d Projects", got)
	}
	older := queue.peek() // a job of this rename that the next one will leave behind
	// A crash between batches leaves the next batch queued where this one ended; running a batch again repeats its work and no more.
	w.runJob(t, queue.take())
	next := queue.take()
	if next == nil {
		t.Fatal("the first batch queued no second one")
	}
	w.runJob(t, next)
	w.runJob(t, next)
	queue.dropRepeats() // the queue holds a job once, whatever the number of times its predecessor ran
	if batches := 2 + w.drain(t, queue); batches != (every+productRefreshBatch-1)/productRefreshBatch {
		t.Errorf("%d batches for %d Projects", batches, every)
	}
	if p := w.mustProductBySlug(t, product.Slug); p.WordsPending {
		t.Error("the words are still pending after the last batch")
	}
	if got := len(w.walk(t, inventory.ProjectQuery{Q: "alpha", Limit: 501})); got != every {
		t.Errorf("the new name finds %d of %d Projects", got, every)
	}
	w.renameAgainAndFinish(t, queue, product.Slug, older, every)
}

// renameAgainAndFinish renames the Product a second time: the job of the first that is left behind does nothing, and when the jobs
// are done the words of the first name are gone and those of the second are there for every Project.
func (w *world) renameAgainAndFinish(t *testing.T, queue *jobQueue, slug string, older []byte, every int) {
	t.Helper()
	if _, err := w.changeProduct(t, w.a, w.mustProductBySlug(t, slug), inventory.ProductChange{Name: ptr("Beta Platform")}); err != nil {
		t.Fatal(err)
	}
	if queue.size() != 1 {
		t.Fatalf("the second rename queued %d jobs", queue.size())
	}
	w.runJob(t, older)
	if p := w.mustProductBySlug(t, slug); !p.WordsPending || queue.size() != 1 {
		t.Errorf("a job of an older rename went on: pending %v, %d jobs queued", p.WordsPending, queue.size())
	}
	w.drain(t, queue)
	if got, old := len(w.walk(t, inventory.ProjectQuery{Q: "beta", Limit: 501})), len(w.walk(t, inventory.ProjectQuery{Q: "alpha", Limit: 501})); got != every || old != 0 {
		t.Errorf("after the second rename: beta finds %d of %d, alpha finds %d", got, every, old)
	}
	if p := w.mustProductBySlug(t, slug); p.WordsPending || p.Name != "Beta Platform" {
		t.Errorf("the Product: %+v", p)
	}
}

// drain runs the jobs in the queue, and the ones they queue, to the end, and returns how many ran.
func (w *world) drain(t *testing.T, queue *jobQueue) (ran int) {
	t.Helper()
	for job := queue.take(); job != nil; job = queue.take() {
		w.runJob(t, job)
		ran++
	}
	return ran
}

// productRefreshBatch is the size of a batch of the words job.
const productRefreshBatch = 500

func (w *world) mustProductBySlug(t *testing.T, slug string) inventory.Product {
	t.Helper()
	var p inventory.Product
	if err := w.as(t, alice, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.r.Product(ctx, u, slug)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p
}

// A Product with few Projects is renamed in the unit of the rename, with no job and nothing pending; a server with no job queue cannot
// rename a Product with many.
func TestARenameWithFewProjectsNeedsNoJobAndWithManyNeedsTheQueue(t *testing.T) {
	w := newWorld(t)
	queue := &jobQueue{}
	w.r.UseJobs(queue)
	_, _, rare := fillScaleOf(t, w, 2, 10)
	renamed, err := w.changeProduct(t, w.a, rare, inventory.ProductChange{Name: ptr("Zebra Unit")})
	if err != nil || renamed.Name != "Zebra Unit" || renamed.WordsPending || queue.take() != nil {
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
