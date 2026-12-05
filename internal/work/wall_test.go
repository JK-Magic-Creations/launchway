package work_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"github.com/jk-magic-creations/launchway/internal/work"
)

// The wall (docs/development/the-wall.md), stage S4.1 part 1 (schema 93): the work items of an Organization, what hangs on
// them, its comments, links, reactions, time entries and decision records are its own. Organizations A (acme) and B (bravo) each
// keep work in a project of the same name, with the same titles and the same numbers; an empty control (empty) has none.
// On SQLite and, with LAUNCHWAY_TEST_POSTGRES set, on PostgreSQL.

type wallWork struct {
	t       *testing.T
	e       *engine.Engine
	env     *store.Env
	s       *work.Store
	addr    string
	a, b, c store.Scope
}

func (w *wallWork) in(sc store.Scope) context.Context {
	return store.WithScope(context.Background(), sc)
}

// openWall opens an engine with several Organizations on and makes the three. The database has the wall built (the work keys
// are composite, so that two Organizations may use the same project name), with the row-level security these tests are about.
func openWall(t *testing.T) *wallWork {
	t.Helper()
	addr := testdb.NewWalledFull(t)
	e, err := engine.Open(engine.Options{Database: addr, MultiBase: true, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	mk := func(handle string) store.Scope {
		b, err := e.Bases().CreateBase(context.Background(), store.NewBase{Handle: handle, Host: handle + ".example.test", Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		sc, err := e.Bases().ServiceScope(context.Background(), b.ID)
		if err != nil {
			t.Fatal(err)
		}
		return sc
	}
	env := e.StoreEnv()
	return &wallWork{t: t, e: e, env: env, s: work.New(txDB{e.Database()}, env), addr: addr, a: mk("acme"), b: mk("bravo"), c: mk("empty")}
}

type seeded struct {
	item, other *work.Item
	comment     *work.Comment
	link        *work.Link
	code        *work.CodeLink
}

// seed gives an Organization the same work the other has: the same project, titles, labels, comment text and link kinds.
func (w *wallWork) seed(sc store.Scope) seeded {
	w.t.Helper()
	ctx := w.in(sc)
	var out seeded
	var err error
	if out.item, err = w.s.Create(ctx, ada, work.NewItem{Scope: proj, Title: "Fix login", Labels: []string{"ui"}, Assignees: []string{"bob"}, Criteria: []string{"it works"}}); err != nil {
		w.t.Fatal(err)
	}
	if out.other, err = w.s.Create(ctx, ada, work.NewItem{Scope: proj, Title: "Fix logout"}); err != nil {
		w.t.Fatal(err)
	}
	if out.comment, err = w.s.AddComment(ctx, ada, out.item.Ref, "same words"); err != nil {
		w.t.Fatal(err)
	}
	if out.link, err = w.s.AddLink(ctx, ada, out.item.Ref, work.LinkBlocks, out.other.Ref); err != nil {
		w.t.Fatal(err)
	}
	if out.code, err = w.s.LinkCode(ctx, ada, out.item.Ref, work.CodeLink{Kind: work.CodeCommit, Repo: "acme/shop", Ref: strings.Repeat("a", 40)}); err != nil {
		w.t.Fatal(err)
	}
	if _, err = w.s.React(ctx, ada, false, out.item.ID, "thumbs_up", true); err != nil {
		w.t.Fatal(err)
	}
	if _, err = w.s.LogTime(ctx, ada, out.item.Ref, 30, "2026-03-02", "same note"); err != nil {
		w.t.Fatal(err)
	}
	if _, err = w.s.StartTimer(ctx, ada, out.other.Ref); err != nil {
		w.t.Fatal(err)
	}
	if _, err = w.s.EditComment(ctx, ada, out.comment.ID, "same words, edited"); err != nil {
		w.t.Fatal(err)
	}
	dec, err := w.s.Create(ctx, ada, work.NewItem{Scope: proj, Title: "Which database", Type: work.TypeDecision})
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err = w.s.AcceptDecision(ctx, ada, dec.Ref, "SQLite for one, PostgreSQL for many"); err != nil {
		w.t.Fatal(err)
	}
	return out
}

// same says two errors have the same words once the id asked for is taken out: belonging to another Organization is not told
// apart from not existing.
func same(t *testing.T, what string, got, want error) {
	t.Helper()
	if got == nil || want == nil {
		t.Fatalf("%s: got %v, want %v (both must be errors)", what, got, want)
	}
	strip := func(e error) string {
		m := e.Error()
		return m[:strings.LastIndex(m, " ")]
	}
	if strip(got) != strip(want) {
		t.Errorf("%s: another Organization's thing answers %q, a thing that does not exist answers %q", what, got, want)
	}
}

func TestWorkOfOneOrganizationIsNotReachableFromAnother(t *testing.T) {
	w := openWall(t)
	sa, sb := w.seed(w.a), w.seed(w.b)
	ca, cb, cc := w.in(w.a), w.in(w.b), w.in(w.c)

	// The same project name gives each Organization its own numbers and prefix.
	if sa.item.Ref != "SHOP-1" || sb.item.Ref != "SHOP-1" || sa.other.Ref != "SHOP-2" || sb.other.Ref != "SHOP-2" {
		t.Fatalf("refs: A %s %s, B %s %s", sa.item.Ref, sa.other.Ref, sb.item.Ref, sb.other.Ref)
	}
	if sa.item.ID == sb.item.ID {
		t.Fatal("two Organizations were given the same item id")
	}

	// READ. Each Organization reads its own SHOP-1; the control reads nothing; an id of the other's is as unknown as one made up.
	for _, c := range []struct {
		ctx  context.Context
		name string
		want *work.Item
	}{{ca, "A", sa.item}, {cb, "B", sb.item}} {
		got, err := w.s.Get(c.ctx, ada, "SHOP-1")
		if err != nil || got.ID != c.want.ID || got.Title != "Fix login" || len(got.Labels) != 1 || len(got.Assignees) != 1 || len(got.Criteria) != 1 || got.Comments != 1 {
			t.Fatalf("%s reads its own item: %+v %v", c.name, got, err)
		}
	}
	_, errRef := w.s.Get(cc, ada, "SHOP-1")
	if errRef == nil {
		t.Fatal("the control read an item by ref")
	}
	_, errMissing := w.s.Get(cb, ada, "wi_doesnotexist")
	_, errOther := w.s.Get(cb, ada, sa.item.ID)
	same(t, "get an item of another Organization by id", errOther, errMissing)
	if _, err := w.s.Get(cc, ada, sa.item.ID); err == nil {
		t.Fatal("the control read A's item by id")
	}
	for _, c := range []struct {
		ctx  context.Context
		name string
		n    int
	}{{ca, "A", 3}, {cb, "B", 3}, {cc, "the control", 0}} {
		page, err := w.s.List(c.ctx, ada, work.ListOptions{})
		if err != nil || len(page.Items) != c.n || page.Total != c.n {
			t.Fatalf("%s lists %d items (total %d), want %d: %v", c.name, len(page.Items), page.Total, c.n, err)
		}
		for _, it := range page.Items {
			if it.ID == sa.item.ID && c.name != "A" || it.ID == sb.item.ID && c.name != "B" {
				t.Fatalf("%s lists an item of another Organization: %+v", c.name, it)
			}
		}
	}
	if page, _ := w.s.List(cb, ada, work.ListOptions{Query: "label:ui assignee:bob"}); len(page.Items) != 1 || page.Items[0].ID != sb.item.ID {
		t.Fatalf("B's filtered list reached beyond B: %+v", page)
	}
	if _, err := w.s.Comments(cb, ada, sa.item.ID); err == nil {
		t.Fatal("B read A's comments")
	}
	if got, err := w.s.Comments(cb, ada, sb.item.Ref); err != nil || len(got) != 1 || got[0].ID == sa.comment.ID {
		t.Fatalf("B's comments: %+v %v", got, err)
	}
	if got, err := w.s.Links(cb, ada, sb.item.Ref); err != nil || len(got) != 1 || got[0].ID != sb.link.ID {
		t.Fatalf("B's links: %+v %v", got, err)
	}
	if got, err := w.s.CodeLinks(cb, ada, sb.item.Ref); err != nil || len(got) != 1 || got[0].ID != sb.code.ID {
		t.Fatalf("B's code links: %+v %v", got, err)
	}
	if got, err := w.s.ItemsForCode(cb, ada, work.CodeCommit, "acme/shop", strings.Repeat("a", 40)); err != nil || len(got) != 1 || got[0].ID != sb.item.ID {
		t.Fatalf("B finds the items tied to the commit: %+v %v", got, err)
	}
	if got, err := w.s.ItemsForCode(cc, ada, work.CodeCommit, "acme/shop", strings.Repeat("a", 40)); err != nil || len(got) != 0 {
		t.Fatalf("the control finds items tied to the commit: %+v %v", got, err)
	}
	if got, err := w.s.TimeOn(cb, ada, sa.item.ID); err == nil {
		t.Fatalf("B read the time logged on A's item: %+v", got)
	}

	// WRITE. B changes, comments on, links, reacts to and times work by A's ids: each is refused as an unknown thing.
	if _, err := w.s.Update(cb, ada, sa.item.ID, work.Patch{Title: ptr("hijacked"), AddLabels: []string{"evil"}}); err == nil {
		t.Fatal("B updated A's item")
	}
	if _, err := w.s.AddComment(cb, ada, sa.item.ID, "evil"); err == nil {
		t.Fatal("B commented on A's item")
	}
	if _, err := w.s.EditComment(cb, ada, sa.comment.ID, "evil"); err == nil {
		t.Fatal("B edited A's comment")
	}
	if _, err := w.s.CommentEdits(cb, ada, sa.comment.ID); err == nil {
		t.Fatal("B read the edits of A's comment")
	}
	if _, err := w.s.AddLink(cb, ada, sa.item.ID, work.LinkBlocks, sb.item.Ref); err == nil {
		t.Fatal("B linked A's item")
	}
	if _, err := w.s.LinkCode(cb, ada, sa.item.ID, work.CodeLink{Kind: work.CodeCommit, Repo: "x/y", Ref: "evil"}); err == nil {
		t.Fatal("B tied code to A's item")
	}
	if _, err := w.s.React(cb, ada, false, sa.item.ID, "thumbs_up", true); err == nil {
		t.Fatal("B reacted to A's item")
	}
	if _, err := w.s.Rank(cb, ada, sa.item.ID, work.Position{Where: "top"}); err == nil {
		t.Fatal("B ranked A's item")
	}
	if _, err := w.s.LogTime(cb, ada, sa.item.ID, 5, "2026-03-02", "evil"); err == nil {
		t.Fatal("B logged time on A's item")
	}

	// DELETE. B removes A's link by its id: refused, and the link is still there. B's own is another row.
	err := w.s.RemoveLink(cb, ada, sa.link.ID)
	_, errNoLink := w.s.Links(cb, ada, "wi_doesnotexist")
	if err == nil {
		t.Fatal("B removed A's link")
	}
	_ = errNoLink
	same(t, "remove a link of another Organization", err, w.s.RemoveLink(cb, ada, "wl_doesnotexist"))
	if got, _ := w.s.Links(ca, ada, sa.item.Ref); len(got) != 1 || got[0].ID != sa.link.ID {
		t.Fatalf("A's link after B tried to remove it: %+v", got)
	}

	// A's rows are as they were.
	got, err := w.s.Get(ca, ada, sa.item.Ref)
	if err != nil || got.Title != "Fix login" || got.Version != sa.item.Version || len(got.Labels) != 1 || got.Labels[0] != "ui" || got.Comments != 1 {
		t.Fatalf("A's item after B's attempts: %+v %v", got, err)
	}
	if cm, _ := w.s.Comments(ca, ada, sa.item.Ref); len(cm) != 1 || cm[0].Body != "same words, edited" || cm[0].Edits != 1 {
		t.Fatalf("A's comment after B's attempts: %+v", cm)
	}
	if reacts, _ := w.s.Get(ca, ada, sa.item.Ref); reacts != nil && len(reacts.Reactions) != 1 {
		t.Fatalf("A's reactions after B's attempts: %+v", reacts.Reactions)
	}
	if h, _ := w.s.History(ca, sa.item.ID, 0, 0); len(h) < 2 {
		t.Fatalf("A's history: %+v", h)
	}

	// UPDATE and DELETE inside one's own Organization still work (the control for the checks above).
	up, err := w.s.Update(cb, ada, sb.item.Ref, work.Patch{Title: ptr("B only"), AddLabels: []string{"b"}})
	if err != nil || up.Title != "B only" {
		t.Fatalf("B updates its own item: %+v %v", up, err)
	}
	if again, _ := w.s.Get(ca, ada, sa.item.Ref); again.Title != "Fix login" || len(again.Labels) != 1 {
		t.Fatalf("B's update reached A: %+v", again)
	}
	if err := w.s.RemoveLink(cb, ada, sb.link.ID); err != nil {
		t.Fatalf("B removes its own link: %v", err)
	}
	if got, _ := w.s.Links(ca, ada, sa.item.Ref); len(got) != 1 {
		t.Fatalf("B's removal reached A's links: %+v", got)
	}

	// The control Organization wrote nothing and has nothing of its own anywhere.
	w.countRows(map[string]int{"work_items": 6, "work_comments": 2, "work_decisions": 2})
}

// countRows checks how many rows each work table holds in all (looked at with no Organization set), and that
// the control Organization holds none of them.
func (w *wallWork) countRows(wantItems map[string]int) {
	w.t.Helper()
	// With the policies on the application role sees only the Organization it binds, so the totals are read as the superuser.
	count := func(q string, args ...any) int {
		if testdb.Template() {
			return testdb.SuperuserCount(w.t, w.addr, strings.ReplaceAll(q, "?", "$1"), args...)
		}
		var n int
		if err := w.env.DB.QueryRow(q, args...).Scan(&n); err != nil {
			w.t.Fatal(err)
		}
		return n
	}
	for table, want := range wantItems {
		if n := count(`SELECT COUNT(*) FROM ` + table); n != want {
			w.t.Errorf("%s holds %d rows, want %d", table, n, want)
		}
	}
	for _, table := range workTables {
		if n := count(`SELECT COUNT(*) FROM `+table+` WHERE base_id = ?`, string(w.c.ID())); n != 0 {
			w.t.Errorf("the control Organization holds %d rows of %s", n, table)
		}
	}
}

var workTables = []string{"work_items", "work_scopes", "work_labels", "work_assignees", "work_watchers", "work_criteria", "work_comments", "work_comment_edits",
	"work_links", "work_code_links", "work_reactions", "work_time_entries", "work_decisions"}

// The second lock: connected the way the application does (a role that owns nothing and bypasses nothing), a statement that
// forgot its Organization sees and changes only its own rows, in every one of the tables.
func TestWorkRowLevelSecurityHoldsForTheApplicationRole(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	w := openWall(t)
	sa := w.seed(w.a)
	w.seed(w.b)

	u, err := url.Parse(w.addr)
	if err != nil {
		t.Fatal(err)
	}
	schema := u.Query().Get("search_path")
	var rnd string
	if err := w.env.DB.QueryRow(`SELECT substr(md5(random()::text), 1, 8)`).Scan(&rnd); err != nil {
		t.Fatal(err)
	}
	role := "lw_wk_" + rnd
	for _, stmt := range []string{
		`CREATE ROLE ` + role + ` LOGIN PASSWORD 'wall' NOSUPERUSER NOBYPASSRLS`,
		`GRANT USAGE ON SCHEMA ` + schema + ` TO ` + role,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA ` + schema + ` TO ` + role,
		`GRANT USAGE ON ALL SEQUENCES IN SCHEMA ` + schema + ` TO ` + role,
	} {
		if _, err := w.env.DB.Exec(stmt); err != nil {
			t.Skipf("the test database role cannot create roles (%v)", err)
		}
	}
	t.Cleanup(func() {
		_, _ = w.env.DB.Exec(`DROP OWNED BY ` + role)
		_, _ = w.env.DB.Exec(`DROP ROLE IF EXISTS ` + role)
	})
	u.User = url.UserPassword(role, "wall")
	app, err := store.OpenPool(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	if r, err := env.CheckRole(context.Background()); err != nil || !r.Restricted {
		t.Fatalf("the application role is not bound by the wall: %+v %v", r, err)
	}
	state, err := w.env.RLSState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range workTables {
		if !state[table] {
			t.Errorf("row-level security is not on %s", table)
		}
	}

	// The store's own methods, as the restricted role: B asks for A's ids and for its own.
	err = env.Do(w.b, false, func(q *store.Q) error {
		wt := env.WorkOf(w.b)
		if _, _, _, err := wt.ItemPlace(sa.item.ID); err == nil {
			t.Error("B read the place of A's item")
		}
		if _, err := wt.CommentItem(sa.comment.ID); err == nil {
			t.Error("B read A's comment")
		}
		if _, _, _, err := wt.LinkEnds(sa.link.ID); err == nil {
			t.Error("B read A's link")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// Statements with no Organization predicate, inside B's transaction, in every work table: they see B's rows only, change B's
	// rows only, and a row written under A's name is refused.
	for _, table := range workTables {
		var mine, all int
		if err := w.env.DB.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE base_id = ?`, string(w.b.ID())).Scan(&mine); err != nil {
			t.Fatal(err)
		}
		if err := w.env.DB.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&all); err != nil {
			t.Fatal(err)
		}
		if mine == 0 || all <= mine {
			t.Fatalf("%s: B holds %d of %d rows; the test needs both Organizations to have some", table, mine, all)
		}
		err := env.Do(w.b, true, func(q *store.Q) error {
			var n int
			if err := q.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != mine {
				t.Errorf("%s: an unscoped count inside B's transaction is %d (%v), want B's %d", table, n, err, mine)
			}
			res, err := q.Exec(`DELETE FROM ` + table)
			if err != nil {
				return err
			}
			if c, _ := res.RowsAffected(); int(c) != mine {
				t.Errorf("%s: an unscoped delete inside B's transaction removed %d rows, want only B's %d", table, c, mine)
			}
			return errRollback
		})
		if err != errRollback {
			t.Fatalf("%s: %v", table, err)
		}
		var still int
		if err := w.env.DB.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&still); err != nil || still != all {
			t.Errorf("%s: %d rows after the rolled-back delete, want %d (%v)", table, still, all, err)
		}
		if err := env.Do(w.b, true, func(q *store.Q) error {
			_, err := q.Exec(`UPDATE `+table+` SET base_id = ?`, string(w.a.ID()))
			return err
		}); err == nil {
			t.Errorf("%s: a row moved to another Organization's name was accepted", table)
		}
	}
}

var errRollback = &rollback{}

type rollback struct{}

func (*rollback) Error() string { return "rolled back on purpose" }

// A sweep of expired leases is the sweep of one Organization: B's sweep leaves A's expired claim, and A's item, for A's own sweep,
// which then returns the item and writes its history entry.
func TestLeaseSweepOfOneOrganizationLeavesAnothersClaimsAlone(t *testing.T) {
	w := openWall(t)
	clk := withClock(w.s)
	type org struct {
		sc    store.Scope
		agent *work.Agent
		item  *work.Item
	}
	var orgs []*org
	for i, sc := range []store.Scope{w.a, w.b, w.c} {
		ctx := w.in(sc)
		name := "agent-" + string(rune('a'+i))
		a, _, err := w.s.CreateAgent(ctx, ada, work.NewAgent{Name: name, Scope: work.Scope{Kind: work.ScopeInstallation}, Projects: []string{"acme/*"}, Labels: []string{"agent:docs"}})
		if err != nil {
			t.Fatal(err)
		}
		it, err := w.s.Create(ctx, ada, work.NewItem{Scope: proj, Title: "stuck", Labels: []string{"agent:docs"}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.s.Claim(ctx, a, work.ClaimOptions{Item: it.Ref, Lease: 10 * time.Minute}); err != nil {
			t.Fatal(err)
		}
		orgs = append(orgs, &org{sc, a, it})
	}
	clk.advance(11 * time.Minute)
	a, b, c := orgs[0], orgs[1], orgs[2]

	if n, err := w.s.SweepLeases(w.in(b.sc)); err != nil || n != 1 {
		t.Fatalf("B's sweep released %d claims, want its own 1: %v", n, err)
	}
	got, err := w.s.Get(w.in(a.sc), ada, a.item.Ref)
	if err != nil || got.Claim == nil || got.State != "in_progress" {
		t.Fatalf("B's sweep touched A's claim: %+v state %s %v", got.Claim, got.State, err)
	}
	if n, err := w.s.SweepLeases(w.in(a.sc)); err != nil || n != 1 {
		t.Fatalf("A's own sweep released %d claims, want 1: %v", n, err)
	}
	got, err = w.s.Get(w.in(a.sc), ada, a.item.Ref)
	if err != nil || got.Claim != nil || got.State != "ready" {
		t.Fatalf("A's item after its sweep: %+v state %s %v", got.Claim, got.State, err)
	}
	evs, err := w.s.History(w.in(a.sc), a.item.ID, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range evs {
		found = found || e.Kind == "lease_expired"
	}
	if !found {
		t.Errorf("A's history has no lease_expired entry: %+v", evs)
	}
	if n, err := w.s.SweepLeases(w.in(c.sc)); err != nil || n != 1 {
		t.Fatalf("C's sweep released %d, want 1: %v", n, err)
	}
}

// What ends work is each Organization's own: A's custom workflow calls in_review a closing state, and B, whose project keeps the
// default workflow, still has its in_review item open. The first Organization to ask must not decide for the other.
func TestClosedStatesAreKeptForEachOrganization(t *testing.T) {
	w := openWall(t)
	ca, cb := w.in(w.a), w.in(w.b)
	if err := w.s.PutSettings(ca, proj, work.Settings{States: []work.State{{Key: "backlog", Name: "Backlog", Category: "todo"}, {Key: "in_review", Name: "Shipped", Category: "done"}}}, ada.Actor); err != nil {
		t.Fatal(err)
	}
	ib, err := w.s.Create(cb, ada, work.NewItem{Scope: proj, Title: "in review for B"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Update(cb, ada, ib.Ref, work.Patch{State: ptr("in_review")}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Create(ca, ada, work.NewItem{Scope: proj, Title: "A's item"}); err != nil {
		t.Fatal(err)
	}
	open := func(ctx context.Context) int {
		p, err := w.s.List(ctx, ada, work.ListOptions{Query: "is:open"})
		if err != nil {
			t.Fatal(err)
		}
		return p.Total
	}
	// A asks first, so that its closed states are the ones remembered.
	if n := open(ca); n != 1 {
		t.Fatalf("A has 1 open item, is:open found %d", n)
	}
	if n := open(cb); n != 1 {
		t.Errorf("B's item in review is open in B's workflow, is:open found %d: A's closing state decided for B", n)
	}
}

// agentWithClaim makes an agent for the Organization and an item it holds, for the reads that cover what agents did.
func (w *wallWork) agentWithClaim(sc store.Scope, name, title string) (*work.Agent, *work.Item) {
	w.t.Helper()
	ctx := w.in(sc)
	a, _, err := w.s.CreateAgent(ctx, ada, work.NewAgent{Name: name, Scope: work.Scope{Kind: work.ScopeInstallation}, Projects: []string{"acme/*"}, Labels: []string{"agent:docs"}})
	if err != nil {
		w.t.Fatal(err)
	}
	it, err := w.s.Create(ctx, ada, work.NewItem{Scope: proj, Title: title, Labels: []string{"agent:docs"}})
	if err != nil {
		w.t.Fatal(err)
	}
	if _, err := w.s.Claim(ctx, a, work.ClaimOptions{Item: it.Ref}); err != nil {
		w.t.Fatal(err)
	}
	return a, it
}

// The reads that cover what agents and people did across items answer for the Organization alone: Spend, the time report, the
// decision list, the agent's queue and the count of items carried over from a sprint. Both Organizations use one project name.
func TestReadsAcrossItemsAreOneOrganizationsOwn(t *testing.T) {
	w := openWall(t)
	ca, cb := w.in(w.a), w.in(w.b)
	w.seed(w.a)
	seedB := w.seed(w.b)
	agentA, itemA := w.agentWithClaim(w.a, "agent-a", "A's costly work")
	agentB, itemB := w.agentWithClaim(w.b, "agent-b", "B's cheap work")
	if _, err := w.s.ReportUsage(ca, agentA, itemA.Ref, work.Usage{Cents: 900, Tokens: 9000, Seconds: 90}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.ReportUsage(cb, agentB, itemB.Ref, work.Usage{Cents: 7, Tokens: 70, Seconds: 7}); err != nil {
		t.Fatal(err)
	}

	t.Run("Spend", func(t *testing.T) {
		rows, err := w.s.Spend(cb, ada)
		if err != nil {
			t.Fatal(err)
		}
		// (The agents themselves are not behind the wall yet; their rows are not asserted here.)
		var projects int
		for _, r := range rows {
			switch {
			case r.Kind == "project" && r.Name == proj.String():
				projects++
				if r.SpentCents != 7 || r.SpentTokens != 70 || r.Seconds != 7 {
					t.Errorf("B's spend on the project is %d cents %d tokens %d seconds; A's 900 cents leaked into it", r.SpentCents, r.SpentTokens, r.Seconds)
				}
			case r.Kind == "item" && r.SpentCents != 7:
				t.Errorf("an item of another Organization is in B's spend: %+v", r)
			}
		}
		if projects != 1 {
			t.Errorf("B's spend has %d rows for the project, want 1: %+v", projects, rows)
		}
	})

	t.Run("time report", func(t *testing.T) {
		if _, err := w.s.LogTime(ca, ada, itemA.Ref, 45, "2026-03-03", "only A's"); err != nil {
			t.Fatal(err)
		}
		// Item ids are only unique inside an Organization (the key is base_id and id), so another Organization may hold an item
		// of the same id: the join to the item must name the Organization too, or B's entry would be told twice, with A's title.
		cols := strings.Split(store.WorkItemCols, ",")
		sel := make([]string, len(cols))
		for i, c := range cols {
			switch c = strings.TrimSpace(c); c {
			case "number":
				c = "number + 1000"
			case "title":
				c = "'the twin in another Organization'"
			}
			sel[i] = c
		}
		if _, err := w.env.DB.Exec(`INSERT INTO work_items(base_id, `+store.WorkItemCols+`) SELECT ?, `+strings.Join(sel, ", ")+` FROM work_items WHERE base_id = ? AND id = ?`,
			string(w.a.ID()), string(w.b.ID()), seedB.item.ID); err != nil {
			t.Fatal(err)
		}
		rep, err := w.s.TimeReport(cb, ada, work.TimeQuery{})
		if err != nil {
			t.Fatal(err)
		}
		if rep.TotalMinutes != 30 || len(rep.Entries) != 1 {
			t.Errorf("B's time report holds %d minutes in %d entries, want its own 30 in 1: %+v", rep.TotalMinutes, len(rep.Entries), rep.Entries)
		}
		repA, err := w.s.TimeReport(ca, ada, work.TimeQuery{})
		if err != nil || repA.TotalMinutes != 75 {
			t.Errorf("A's own report: %+v %v", repA, err)
		}
	})

	t.Run("decisions", func(t *testing.T) {
		d, err := w.s.Create(ca, ada, work.NewItem{Scope: proj, Title: "Only A decides this", Type: work.TypeDecision})
		if err != nil {
			t.Fatal(err)
		}
		rows, err := w.s.ListDecisions(cb, ada, nil, "", "")
		if err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 {
			t.Errorf("B has 1 decision, the list holds %d: %+v", len(rows), rows)
		}
		for _, r := range rows {
			if r.Title == d.Title {
				t.Errorf("A's decision is in B's list: %+v", r)
			}
		}
	})

	t.Run("queue", func(t *testing.T) {
		other, err := w.s.Create(ca, ada, work.NewItem{Scope: proj, Title: "A's waiting work", Labels: []string{"agent:docs"}})
		if err != nil {
			t.Fatal(err)
		}
		extraB, err := w.s.Create(cb, ada, work.NewItem{Scope: proj, Title: "B's waiting work", Labels: []string{"agent:docs"}})
		if err != nil {
			t.Fatal(err)
		}
		q, err := w.s.Queue(cb, agentB, 20)
		if err != nil {
			t.Fatal(err)
		}
		if len(q) != 1 || q[0].ID != extraB.ID {
			t.Errorf("B's queue is its one waiting item, got %d: %+v", len(q), q)
		}
		qa, err := w.s.Queue(ca, agentA, 20)
		if err != nil || len(qa) != 1 || qa[0].ID != other.ID {
			t.Errorf("A's queue: %d %v", len(qa), err)
		}
	})

	t.Run("carried over", func(t *testing.T) {
		// A's history says an item was carried over from a sprint; another Organization's sprint of that name counts none.
		if _, err := w.env.DB.Exec(`INSERT INTO work_events(item_id, at, actor, actor_kind, via, kind, data) VALUES(?,?,?,?,?,?,?)`,
			itemA.ID, 1, "ada", "person", "api", "carried_over", `{"from":"Sprint 1","to":"Sprint 2"}`); err != nil {
			t.Fatal(err)
		}
		if n, err := w.env.WorkOf(w.a).ItemsCarriedOver("Sprint 1"); err != nil || n != 1 {
			t.Fatalf("A counts %d carried over: %v", n, err)
		}
		if n, err := w.env.WorkOf(w.b).ItemsCarriedOver("Sprint 1"); err != nil || n != 0 {
			t.Errorf("B counts %d items carried over from a sprint of A's: %v", n, err)
		}
	})
}

// A condition a caller appends to a store read is one term: a top-level OR in it must not reach past the Organization.
func TestACallersConditionWithAnOrDoesNotReachAnotherOrganization(t *testing.T) {
	w := openWall(t)
	w.seed(w.a)
	w.seed(w.b)
	b := w.env.WorkOf(w.b)
	or := "i.title = 'Fix login' OR i.title = 'Fix logout'"
	if n, err := b.ItemCount(or, nil); err != nil || n != 2 {
		t.Errorf("ItemCount with an OR counts %d, want B's 2: %v", n, err)
	}
	listed := 0
	if err := b.ItemList(or, nil, "i.id", 50, 0, func(store.Row) error { listed++; return nil }); err != nil || listed != 2 {
		t.Errorf("ItemList with an OR returns %d rows, want B's 2: %v", listed, err)
	}
	rows, err := b.TimeEntries(store.TimeFilter{Visible: "1 = 0 OR 1 = 1"}, 100)
	if err != nil || len(rows) != 1 {
		t.Errorf("TimeEntries with an OR returns %d rows, want B's 1: %v", len(rows), err)
	}
	dec, _, err := b.DecisionsList("1 = 0 OR 1 = 1", nil, "", "", 100)
	if err != nil || len(dec) != 1 {
		t.Errorf("DecisionsList with an OR returns %d rows, want B's 1: %v", len(dec), err)
	}
}

// The costliest items are ranked inside the Organization: when A holds the 20 costliest, B still gets its own list.
func TestSpendRanksTheCostliestItemsInsideTheOrganization(t *testing.T) {
	w := openWall(t)
	ca, cb := w.in(w.a), w.in(w.b)
	use := func(sc store.Scope, itemID string, cents int) {
		t.Helper()
		if _, err := w.env.DB.Exec(`INSERT INTO work_usage(agent, item_id, at, tokens, cents, seconds, note) VALUES('someone', ?, 1, 1, ?, 1, '')`, itemID, cents); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 20; i++ {
		it, err := w.s.Create(ca, ada, work.NewItem{Scope: proj, Title: fmt.Sprintf("A costly %d", i)})
		if err != nil {
			t.Fatal(err)
		}
		use(w.a, it.ID, 1000+i)
	}
	mine, err := w.s.Create(cb, ada, work.NewItem{Scope: proj, Title: "B cheap"})
	if err != nil {
		t.Fatal(err)
	}
	use(w.b, mine.ID, 3)
	rows, err := w.s.Spend(cb, ada)
	if err != nil {
		t.Fatal(err)
	}
	var items []work.SpendRow
	for _, r := range rows {
		if r.Kind == "item" {
			items = append(items, r)
		}
	}
	if len(items) != 1 || items[0].Name != mine.Ref || items[0].SpentCents != 3 {
		t.Errorf("B's costliest items are its one item (%s, 3 cents); got %+v", mine.Ref, items)
	}
	if rowsA, err := w.s.Spend(ca, ada); err != nil {
		t.Fatal(err)
	} else {
		n := 0
		for _, r := range rowsA {
			if r.Kind == "item" {
				n++
			}
		}
		if n != 20 {
			t.Errorf("A's list holds %d items, want its 20", n)
		}
	}
}

// A read that stops at its ceiling tells its caller: the comments of an item past the most one read returns come back cut, with
// the cut recorded for the caller to show.
func TestAReadCutAtItsCeilingIsReported(t *testing.T) {
	w := openWall(t)
	s := w.seed(w.a)
	// MaxComments + 1 comments, written in one statement.
	if _, err := w.env.DB.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i <= ?)
		INSERT INTO work_comments(base_id, id, item_id, author, body, created_at) SELECT ?, 'bulk' || i, ?, 'ada', 'x', i FROM n`, work.MaxComments, string(w.a.ID()), s.item.ID); err != nil {
		t.Skipf("the database does not take the bulk insert: %v", err)
	}
	ctx, cuts := work.WithCuts(w.in(w.a))
	cs, err := w.s.Comments(ctx, ada, s.item.Ref)
	if err != nil || len(cs) != work.MaxComments {
		t.Fatalf("%d comments, %v", len(cs), err)
	}
	if got := cuts.List(); len(got) != 1 || got[0] != "the comments of an item" {
		t.Errorf("the cut was not reported: %v", got)
	}
	ctx, cuts = work.WithCuts(w.in(w.b))
	w.seed(w.b)
	if _, err := w.s.Comments(ctx, ada, "SHOP-1"); err != nil || len(cuts.List()) != 0 {
		t.Errorf("a read that fits reported a cut: %v %v", cuts.List(), err)
	}
}
