package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/store/pgpipe"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// These tests need the real schema, which the engine's migrations make, so they open an engine on a database of their
// own: SQLite always, and PostgreSQL as well when LAUNCHWAY_TEST_POSTGRES is set (testdb gives each test a schema).

type pathBaseTest struct {
	addr    string
	env     *store.Env
	a, b, c store.Scope // c is the control: an Organization with nothing in it
}

func openPathBases(t *testing.T) pathBaseTest {
	t.Helper()
	addr := testdb.AsOwner(testdb.New(t)) // opening for several Organizations rebuilds the keys: the owner's work
	e, err := engine.Open(engine.Options{Database: addr, MultiBase: true})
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
	return pathBaseTest{addr: addr, env: e.StoreEnv(), a: mk("acme"), b: mk("bravo"), c: mk("empty")}
}

func pb(step string, order int, covered, passed string) store.PathBase {
	return store.PathBase{
		Project: "web", Branch: "main", PipelineFile: "", StepID: step,
		CoveredSHA: covered, CoveredRun: "run-" + covered, CoveredNumber: order,
		PassedSHA: passed, PassedRun: "run-" + passed, PassedNumber: order,
		Fingerprint: "fp-" + step, FlightOrder: order, UpdatedAt: int64(1000 + order),
	}
}

func advance(t *testing.T, env *store.Env, sc store.Scope, rows ...store.PathBase) int {
	t.Helper()
	var n, dropped int
	err := env.PathBases(sc, true, func(p *store.PathBasesTx) (err error) { n, dropped, err = p.Advance(rows); return })
	if err != nil || dropped != 0 {
		t.Fatalf("advance: dropped %d, %v", dropped, err)
	}
	return n
}

func read(t *testing.T, env *store.Env, sc store.Scope, project, branch string, files []string, limit int) ([]store.PathBase, bool) {
	t.Helper()
	var rows []store.PathBase
	var more bool
	err := env.PathBases(sc, false, func(p *store.PathBasesTx) (err error) {
		rows, more, err = p.Read(project, branch, files, limit)
		return
	})
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return rows, more
}

func TestPathBasesAnotherOrganizationSeesNothingAndMovesNothing(t *testing.T) {
	x := openPathBases(t)
	advance(t, x.env, x.a, pb("test", 5, "aaa", "aaa"))
	if rows, _ := read(t, x.env, x.b, "web", "main", []string{""}, 10); len(rows) != 0 {
		t.Fatalf("Organization B read Organization A's rows: %+v", rows)
	}
	// B advances the same key at a higher order: it makes its own row and leaves A's alone.
	advance(t, x.env, x.b, pb("test", 9, "bbb", "bbb"))
	got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10)
	if len(got) != 1 || got[0].CoveredSHA != "aaa" || got[0].FlightOrder != 5 {
		t.Fatalf("B moved A's row: %+v", got)
	}
	got, _ = read(t, x.env, x.b, "web", "main", []string{""}, 10)
	if len(got) != 1 || got[0].CoveredSHA != "bbb" {
		t.Fatalf("B's own row: %+v", got)
	}
}

// The second lock: connected the way the application does (a role that owns nothing and bypasses nothing), a statement
// that forgot its Organization still sees and changes only its own rows.
func TestPathBasesRowLevelSecurityHoldsForTheApplicationRole(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	x := openPathBases(t)
	advance(t, x.env, x.a, pb("test", 5, "aaa", "aaa"))

	u, err := url.Parse(x.addr)
	if err != nil {
		t.Fatal(err)
	}
	schema := u.Query().Get("search_path")
	var rnd string
	if err := x.env.DB.QueryRow(`SELECT substr(md5(random()::text), 1, 8)`).Scan(&rnd); err != nil {
		t.Fatal(err)
	}
	role := "lw_pb_" + rnd
	for _, stmt := range []string{
		`CREATE ROLE ` + role + ` LOGIN PASSWORD 'wall' NOSUPERUSER NOBYPASSRLS`,
		`GRANT USAGE ON SCHEMA ` + schema + ` TO ` + role,
		`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA ` + schema + ` TO ` + role,
	} {
		if _, err := x.env.DB.Exec(stmt); err != nil {
			t.Skipf("the test database role cannot create roles (%v)", err)
		}
	}
	t.Cleanup(func() {
		_, _ = x.env.DB.Exec(`DROP OWNED BY ` + role)
		_, _ = x.env.DB.Exec(`DROP ROLE IF EXISTS ` + role)
	})
	u.User = url.UserPassword(role, "wall")
	app, err := pgpipe.Open(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	if r, err := env.CheckRole(context.Background()); err != nil || !r.Restricted {
		t.Fatalf("the application role is not bound by the wall: %+v %v", r, err)
	}

	// The store's own methods, as the restricted role.
	if rows, _ := read(t, env, x.b, "web", "main", []string{""}, 10); len(rows) != 0 {
		t.Fatalf("B read A's rows: %+v", rows)
	}
	advance(t, env, x.b, pb("test", 9, "bbb", "bbb"))
	if got, _ := read(t, env, x.a, "web", "main", []string{""}, 10); len(got) != 1 || got[0].CoveredSHA != "aaa" {
		t.Fatalf("B moved A's row: %+v", got)
	}

	// Statements with no Organization predicate, inside B's transaction: they find A's row neither to read nor to change,
	// and a row written under A's name is refused.
	err = env.Do(x.b, true, func(q *store.Q) error {
		var n int
		if err := q.QueryRow(`SELECT count(*) FROM path_bases`).Scan(&n); err != nil || n != 1 {
			t.Errorf("an unscoped count inside B's transaction is %d (%v), want B's one row", n, err)
		}
		res, err := q.Exec(`UPDATE path_bases SET covered_sha = 'evil'`)
		if err != nil {
			return err
		}
		if c, _ := res.RowsAffected(); c != 1 {
			t.Errorf("an unscoped update inside B's transaction changed %d rows, want only B's one", c)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = env.Do(x.b, true, func(q *store.Q) error {
		_, err := q.Exec(`INSERT INTO path_bases(base_id, project, branch, pipeline_file, step_id, covered_sha, fingerprint, flight_order, updated_at)
			VALUES (?, 'web', 'main', '', 'other', 'x', 'f', 1, 1)`, string(x.a.ID()))
		return err
	})
	if err == nil {
		t.Fatal("a row written under another Organization's name was accepted")
	}
	if got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10); len(got) != 1 || got[0].CoveredSHA != "aaa" {
		t.Fatalf("A's row after B's unscoped statements: %+v", got)
	}
}

func TestPathBasesAdvanceNeverMovesToALowerOrder(t *testing.T) {
	x := openPathBases(t)
	advance(t, x.env, x.a, pb("test", 5, "five", "five"))
	// A re-run of an older Flight finishes late: nothing moves back.
	advance(t, x.env, x.a, pb("test", 3, "three", "three"))
	got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10)
	if len(got) != 1 || got[0].CoveredSHA != "five" || got[0].FlightOrder != 5 || got[0].CoveredRun != "run-five" || got[0].UpdatedAt != 1005 {
		t.Fatalf("a lower order moved the row: %+v", got)
	}
	// An equal order may update (the same Flight finishing again after a resume).
	next := pb("test", 5, "five-b", "five-b")
	next.Fingerprint = "changed"
	advance(t, x.env, x.a, next)
	got, _ = read(t, x.env, x.a, "web", "main", []string{""}, 10)
	if len(got) != 1 || got[0].CoveredSHA != "five-b" || got[0].Fingerprint != "changed" {
		t.Fatalf("an equal order did not update: %+v", got)
	}
	// A higher one does too, and a mixed call moves only the rows it may.
	advance(t, x.env, x.a, pb("test", 7, "seven", "seven"), pb("lint", 2, "two", "two"))
	got, _ = read(t, x.env, x.a, "web", "main", []string{""}, 10)
	if len(got) != 2 || got[0].StepID != "lint" || got[0].CoveredSHA != "two" || got[1].StepID != "test" || got[1].CoveredSHA != "seven" {
		t.Fatalf("a mixed call: %+v", got)
	}
}

func TestPathBasesAdvanceWithNoPassedCommitKeepsTheOldOne(t *testing.T) {
	x := openPathBases(t)
	advance(t, x.env, x.a, pb("deploy", 4, "four", "four"))
	// Found not needed at a later commit: covered moves, where it last passed does not.
	skip := pb("deploy", 6, "six", "")
	skip.PassedRun, skip.PassedNumber = "", 0
	advance(t, x.env, x.a, skip)
	got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10)
	if len(got) != 1 {
		t.Fatalf("rows: %+v", got)
	}
	r := got[0]
	if r.CoveredSHA != "six" || r.CoveredRun != "run-six" || r.CoveredNumber != 6 || r.FlightOrder != 6 {
		t.Fatalf("the covered columns did not move: %+v", r)
	}
	if r.PassedSHA != "four" || r.PassedRun != "run-four" || r.PassedNumber != 4 {
		t.Fatalf("the passed commit, Flight and number were not kept: %+v", r)
	}
	// A first row with no passed commit starts with none.
	first := pb("new", 1, "one", "")
	first.PassedRun, first.PassedNumber = "", 0
	advance(t, x.env, x.a, first)
	got, _ = read(t, x.env, x.a, "web", "main", []string{""}, 10)
	for _, r := range got {
		if r.StepID == "new" && (r.PassedSHA != "" || r.PassedRun != "" || r.PassedNumber != 0) {
			t.Fatalf("a first row invented a passed commit: %+v", r)
		}
	}
}

func TestPathBasesAdvanceTakesUpTo501RowsInOneCallAndNoMore(t *testing.T) {
	x := openPathBases(t)
	var rows []store.PathBase
	for i := 0; i < store.PathBasesMaxRows; i++ {
		rows = append(rows, pb(fmt.Sprintf("step-%04d", i), 1, "c", "c"))
	}
	if n := advance(t, x.env, x.a, rows...); n != store.PathBasesMaxRows {
		t.Fatalf("wrote %d rows, want %d", n, store.PathBasesMaxRows)
	}
	err := x.env.PathBases(x.a, true, func(p *store.PathBasesTx) error {
		_, _, err := p.Advance(append(rows, pb("one-too-many", 1, "c", "c")))
		return err
	})
	if err == nil {
		t.Fatal("more rows than the limit were accepted")
	}
	err = x.env.PathBases(x.a, true, func(p *store.PathBasesTx) error {
		_, _, err := p.Advance([]store.PathBase{pb("same", 1, "c", "c"), pb("same", 2, "d", "d")})
		return err
	})
	if err == nil {
		t.Fatal("two rows of one key in one call were accepted")
	}
}

func TestPathBasesReadKeepsToItsLimitProjectAndBranchInKeyOrder(t *testing.T) {
	x := openPathBases(t)
	mk := func(project, branch, file, step string) store.PathBase {
		r := pb(step, 1, "c", "c")
		r.Project, r.Branch, r.PipelineFile = project, branch, file
		return r
	}
	advance(t, x.env, x.a,
		mk("web", "main", "deploy.yml", "b"), mk("web", "main", "", "z"), mk("web", "main", "", "a"), mk("web", "main", "deploy.yml", "a"),
		mk("web", "main", "other.yml", "a"),
		mk("web", "dev", "", "a"), mk("api", "main", "", "a"))

	got, more := read(t, x.env, x.a, "web", "main", []string{"deploy.yml", ""}, 10)
	var keys []string
	for _, r := range got {
		if r.Project != "web" || r.Branch != "main" {
			t.Fatalf("a row of another project or branch: %+v", r)
		}
		keys = append(keys, r.PipelineFile+"|"+r.StepID)
	}
	if want := "|a,|z,deploy.yml|a,deploy.yml|b"; strings.Join(keys, ",") != want || more {
		t.Fatalf("rows %v more=%v, want %s (only the asked files, in key order)", keys, more, want)
	}
	got, more = read(t, x.env, x.a, "web", "main", []string{"deploy.yml", ""}, 3)
	if len(got) != 3 || !more || got[2].PipelineFile != "deploy.yml" || got[2].StepID != "a" {
		t.Fatalf("limit 3: %d rows more=%v %+v", len(got), more, got)
	}
	if got, more = read(t, x.env, x.a, "web", "main", []string{"deploy.yml", ""}, 4); len(got) != 4 || more {
		t.Fatalf("limit 4 of 4: %d rows more=%v", len(got), more)
	}
	// The hard ceiling holds whatever the caller asks for.
	var many []store.PathBase
	for i := 0; i < store.PathBasesMaxRows; i++ {
		many = append(many, mk("big", "main", "", fmt.Sprintf("s%04d", i)))
	}
	advance(t, x.env, x.a, many...)
	err := x.env.PathBases(x.a, false, func(p *store.PathBasesTx) error {
		rows, more, err := p.Read("big", "main", []string{""}, 1<<30)
		if err != nil || len(rows) != store.PathBasesMaxRows || more {
			t.Errorf("an enormous limit: %d rows more=%v err=%v", len(rows), more, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// No files, no statement; too many files is a refusal.
	if got, _ := read(t, x.env, x.a, "web", "main", nil, 10); len(got) != 0 {
		t.Fatalf("no files read %d rows", len(got))
	}
	files := make([]string, store.PathBasesMaxFiles+1)
	err = x.env.PathBases(x.a, false, func(p *store.PathBasesTx) error {
		_, _, err := p.Read("web", "main", files, 10)
		return err
	})
	if err == nil {
		t.Fatal("more files than the limit were accepted")
	}
}

func TestPathBasesSweepDeletesOnlyOldRowsAtMostMaxAndOnlyOurOwn(t *testing.T) {
	x := openPathBases(t)
	old := func(step string, at int64) store.PathBase {
		r := pb(step, 1, "c", "c")
		r.UpdatedAt = at
		return r
	}
	advance(t, x.env, x.a, old("a", 10), old("b", 20), old("c", 30), old("d", 40), old("fresh", 500), old("edge", 100))
	advance(t, x.env, x.b, old("a", 10), old("b", 20))

	sweep := func(sc store.Scope, before int64, max int) int {
		t.Helper()
		var n int
		err := x.env.PathBases(sc, true, func(p *store.PathBasesTx) (err error) { n, err = p.Sweep(before, max); return })
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	left := func(sc store.Scope) []string {
		rows, _ := read(t, x.env, sc, "web", "main", []string{""}, 100)
		var s []string
		for _, r := range rows {
			s = append(s, r.StepID)
		}
		return s
	}
	if n := sweep(x.a, 100, 2); n != 2 {
		t.Fatalf("deleted %d, want the maximum of 2", n)
	}
	// The oldest go first; a row at the cut-off itself is not older than it.
	if got := strings.Join(left(x.a), ","); got != "c,d,edge,fresh" {
		t.Fatalf("after the first batch: %s", got)
	}
	if n := sweep(x.a, 100, 10); n != 2 {
		t.Fatalf("deleted %d, want the last two old rows", n)
	}
	if got := strings.Join(left(x.a), ","); got != "edge,fresh" {
		t.Fatalf("after the second batch: %s", got)
	}
	if n := sweep(x.a, 100, 10); n != 0 {
		t.Fatalf("a sweep with nothing old deleted %d", n)
	}
	if got := strings.Join(left(x.b), ","); got != "a,b" {
		t.Fatalf("another Organization's rows were swept: %s", got)
	}
	if n := sweep(x.b, 100, 0); n != 0 {
		t.Fatalf("a maximum of 0 deleted %d", n)
	}
	if n := sweep(x.b, 100, store.PathBasesSweepMax+1000); n != 2 {
		t.Fatalf("B's own sweep deleted %d", n)
	}
}

// The wall's control case: a thing in another Organization and a thing that exists nowhere give the same answer, and so
// does an Organization that has nothing at all.
func TestPathBasesAnotherOrganizationsRowAndNoRowAtAllAnswerAlike(t *testing.T) {
	x := openPathBases(t)
	advance(t, x.env, x.a, pb("test", 5, "aaa", "aaa"))
	type answer struct {
		rows []store.PathBase
		more bool
		err  error
	}
	ask := func(sc store.Scope, project string) (a answer) {
		a.err = x.env.PathBases(sc, false, func(p *store.PathBasesTx) (err error) {
			a.rows, a.more, err = p.Read(project, "main", []string{""}, 10)
			return
		})
		return
	}
	otherOrg := ask(x.b, "web")            // A's project, asked by B
	nowhere := ask(x.b, "no-such-project") // exists in no Organization
	control := ask(x.c, "web")             // the empty Organization
	if !reflect.DeepEqual(otherOrg, nowhere) || !reflect.DeepEqual(otherOrg, control) {
		t.Fatalf("answers differ: another Organization's %+v, nowhere %+v, empty Organization %+v", otherOrg, nowhere, control)
	}
	// A sweep says the same too: nothing of its own to delete, whatever others hold.
	sweep := func(sc store.Scope) (n int, err error) {
		err = x.env.PathBases(sc, true, func(p *store.PathBasesTx) (err error) { n, err = p.Sweep(1<<40, 10); return })
		return
	}
	nb, eb := sweep(x.b)
	nc, ec := sweep(x.c)
	if nb != 0 || nc != 0 || eb != nil || ec != nil {
		t.Fatalf("sweeps: B %d %v, empty Organization %d %v", nb, eb, nc, ec)
	}
	if got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10); len(got) != 1 {
		t.Fatalf("A lost its row to another Organization's sweep: %+v", got)
	}
}

func TestPathBasesAdvanceDropsRowsWithTooLongAKeyAndWritesTheRest(t *testing.T) {
	x := openPathBases(t)
	long := pb("long", 1, "c", "c")
	long.Branch = strings.Repeat("b", store.PathBasesMaxKeyBytes) // the key is over the bound, which PostgreSQL could not index
	exact := pb("exact", 1, "c", "c")
	exact.Branch = strings.Repeat("e", store.PathBasesMaxKeyBytes-len(exact.Project)-len(exact.StepID)) // at the bound: kept
	var written, dropped int
	err := x.env.PathBases(x.a, true, func(p *store.PathBasesTx) (err error) {
		written, dropped, err = p.Advance([]store.PathBase{pb("one", 1, "c", "c"), long, pb("two", 1, "c", "c"), exact})
		return
	})
	if err != nil || written != 3 || dropped != 1 {
		t.Fatalf("written %d dropped %d err %v, want 3 written and 1 dropped", written, dropped, err)
	}
	if got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10); len(got) != 2 {
		t.Fatalf("the normal rows: %+v", got)
	}
	if got, _ := read(t, x.env, x.a, "web", exact.Branch, []string{""}, 10); len(got) != 1 {
		t.Fatalf("the row at the bound: %+v", got)
	}
	// Reading a branch whose key cannot exist gives nothing, not an error.
	if got, more := read(t, x.env, x.a, "web", long.Branch, []string{""}, 10); len(got) != 0 || more {
		t.Fatalf("a read of an over-long branch: %+v %v", got, more)
	}
	// ...and it does not even ask the database.
	var seen []recordedQuery
	env := *x.env
	env.DB = recordingConn{x.env.DB, &seen}
	if err := env.PathBases(x.a, false, func(p *store.PathBasesTx) error {
		_, _, err := p.Read("web", long.Branch, []string{""}, 10)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, q := range seen {
		if strings.Contains(q.sql, "FROM path_bases") {
			t.Fatalf("a read of an over-long branch sent a statement: %q", q.sql)
		}
	}
	// Only over-long rows: nothing is sent, and they are all counted.
	err = x.env.PathBases(x.a, true, func(p *store.PathBasesTx) (err error) {
		written, dropped, err = p.Advance([]store.PathBase{long})
		return
	})
	if err != nil || written != 0 || dropped != 1 {
		t.Fatalf("only a long row: written %d dropped %d err %v", written, dropped, err)
	}
}

func TestPathBasesAdvanceRefusesNonsenseRows(t *testing.T) {
	x := openPathBases(t)
	advance(t, x.env, x.a, pb("keep", 1, "c", "c"))
	noCovered := pb("a", 1, "", "c")
	passedFlightNoCommit := pb("b", 1, "c", "")
	passedFlightNoCommit.PassedNumber = 0
	passedNumberNoCommit := pb("c", 1, "c", "")
	passedNumberNoCommit.PassedRun = ""
	for name, bad := range map[string]store.PathBase{"no covered commit": noCovered, "a passed Flight but no passed commit": passedFlightNoCommit, "a passed number but no passed commit": passedNumberNoCommit} {
		err := x.env.PathBases(x.a, true, func(p *store.PathBasesTx) error {
			_, _, err := p.Advance([]store.PathBase{pb("fine", 1, "c", "c"), bad})
			return err
		})
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// Refusing is all or nothing: the good row beside the bad ones was not written.
	if got, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10); len(got) != 1 || got[0].StepID != "keep" {
		t.Fatalf("rows after the refusals: %+v", got)
	}
}

// The statement itself must carry the limit, not only the Go code that trims the rows, or a branch with many rows would be
// read in full before being cut. These wrappers record what the store sends to the database.
type recordedQuery struct {
	sql  string
	args []any
}
type recordingConn struct {
	store.Conn
	queries *[]recordedQuery
}
type recordingTx struct {
	store.Tx
	queries *[]recordedQuery
}

func (c recordingConn) Query(q string, a ...any) (*sql.Rows, error) {
	*c.queries = append(*c.queries, recordedQuery{q, a})
	return c.Conn.Query(q, a...)
}
func (c recordingConn) Begin() (store.Tx, error) {
	tx, err := c.Conn.Begin()
	return recordingTx{tx, c.queries}, err
}
func (t recordingTx) Query(q string, a ...any) (*sql.Rows, error) {
	*t.queries = append(*t.queries, recordedQuery{q, a})
	return t.Tx.Query(q, a...)
}

// On PostgreSQL the store reads through Bound and BeginBound (the binding travels with the statement); they are recorded too.
type recordingQuerier struct {
	store.Querier
	queries *[]recordedQuery
}

func (r recordingQuerier) Query(q string, a ...any) (*sql.Rows, error) {
	*r.queries = append(*r.queries, recordedQuery{q, a})
	return r.Querier.Query(q, a...)
}

type recordingBoundTx struct {
	store.BoundTx
	queries *[]recordedQuery
}

func (t recordingBoundTx) Query(q string, a ...any) (*sql.Rows, error) {
	*t.queries = append(*t.queries, recordedQuery{q, a})
	return t.BoundTx.Query(q, a...)
}

func (c recordingConn) Bound(ctx context.Context, b store.Binding) store.Querier {
	return recordingQuerier{c.Conn.(store.BoundConn).Bound(ctx, b), c.queries}
}

func (c recordingConn) BeginBound(ctx context.Context, b store.Binding) (store.BoundTx, error) {
	tx, err := c.Conn.(store.BoundConn).BeginBound(ctx, b)
	if err != nil {
		return nil, err
	}
	return recordingBoundTx{tx, c.queries}, nil
}

func TestPathBasesReadPutsTheLimitInTheStatement(t *testing.T) {
	x := openPathBases(t)
	var rows []store.PathBase
	for i := 0; i < 12; i++ {
		rows = append(rows, pb(fmt.Sprintf("s%02d", i), 1, "c", "c"))
	}
	advance(t, x.env, x.a, rows...)
	var seen []recordedQuery
	env := *x.env
	env.DB = recordingConn{x.env.DB, &seen}
	err := env.PathBases(x.a, false, func(p *store.PathBasesTx) error {
		got, more, err := p.Read("web", "main", []string{""}, 5)
		if err != nil || len(got) != 5 || !more {
			t.Errorf("read: %d rows more=%v %v", len(got), more, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var reads []recordedQuery
	for _, q := range seen {
		if strings.Contains(q.sql, "FROM path_bases") {
			reads = append(reads, q)
		}
	}
	if len(reads) != 1 {
		t.Fatalf("a read sent %d statements on the table, want 1", len(reads))
	}
	q := reads[0]
	if !strings.HasSuffix(strings.TrimSpace(q.sql), "LIMIT ?") || q.args[len(q.args)-1] != 6 {
		t.Fatalf("the statement carries no limit of the caller's plus one: %q %v", q.sql, q.args)
	}
}

func TestPathBasesReadAndSweepHoldTheirCeilings(t *testing.T) {
	x := openPathBases(t)
	var rows []store.PathBase
	for i := 0; i < 12; i++ {
		r := pb(fmt.Sprintf("s%02d", i), 1, "c", "c")
		r.UpdatedAt = int64(10 + i)
		rows = append(rows, r)
	}
	advance(t, x.env, x.a, rows...)
	store.LowerPathBaseCeilings(t, 7, 4)
	if got, more := read(t, x.env, x.a, "web", "main", []string{""}, 1000); len(got) != 7 || !more {
		t.Fatalf("a read asking for more than the ceiling returned %d rows more=%v, want 7 and more", len(got), more)
	}
	var n int
	err := x.env.PathBases(x.a, true, func(p *store.PathBasesTx) (err error) { n, err = p.Sweep(1000, 1000); return })
	if err != nil || n != 4 {
		t.Fatalf("a sweep asking for more than the ceiling deleted %d (%v), want 4", n, err)
	}
}

func TestPathBasesSweepTakesTheOldestFirstNotTheFirstInKeyOrder(t *testing.T) {
	x := openPathBases(t)
	at := func(step string, when int64) store.PathBase {
		r := pb(step, 1, "c", "c")
		r.UpdatedAt = when
		return r
	}
	// Key order a, b, c, d; age order c, b, a, d.
	advance(t, x.env, x.a, at("a", 300), at("b", 200), at("c", 100), at("d", 400))
	var n int
	err := x.env.PathBases(x.a, true, func(p *store.PathBasesTx) (err error) { n, err = p.Sweep(1000, 2); return })
	if err != nil || n != 2 {
		t.Fatalf("deleted %d (%v)", n, err)
	}
	rest, _ := read(t, x.env, x.a, "web", "main", []string{""}, 10)
	if len(rest) != 2 || rest[0].StepID != "a" || rest[1].StepID != "d" {
		t.Fatalf("the two oldest (c and b) should have gone, left: %+v", rest)
	}
}
