package engine

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// PostgreSQL, as the restricted role (not the owner, no BYPASSRLS), with row-level security on. A transaction a caller begins
// and hands to the store is bound to its Organization when the store first uses it, whatever this process did about row-level
// security; a second Organization on the same transaction is refused loudly; and a connection pool cannot be handed over at all
// (store.Env.Bind takes a Tx, so passing a pool does not compile).
func TestABoundTransactionSeesItsOrganizationAndRefusesAnotherAsTheRestrictedRole(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	addr := testdb.New(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	fillRunnersCaches(t, e, tb.a, "AAA")
	fillRunnersCaches(t, e, tb.b, "BBB")
	app := appRole(t, e, addr)
	// An Env of its own that never enabled row-level security: the setting is set whether or not it did.
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	if role, err := env.CheckRole(context.Background()); err != nil || !role.Restricted {
		t.Fatalf("the application role is not bound by the wall: %+v %v", role, err)
	}
	tx, err := env.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	bound, err := env.Bind(tx, tb.a, nil)
	if err != nil {
		t.Fatal(err)
	}
	ct := env.CachesIn(bound)
	if row, err := ct.Row("cch-same"); err != nil || row.Key != "k-AAA" {
		t.Fatalf("a bound transaction as the restricted role reads A's entry: %+v %v", row, err)
	}
	// Binding again for the same Organization is the same binding; for another it is refused, and A's binding still holds.
	if again, err := env.Bind(tx, tb.a, bound); err != nil || again != bound {
		t.Errorf("binding the same Organization twice: %v", err)
	}
	if _, err := env.Bind(tx, tb.b, bound); !errors.Is(err, store.ErrScopeConflict) {
		t.Errorf("binding a second Organization on one transaction: %v, want ErrScopeConflict", err)
	}
	if row, err := ct.Row("cch-same"); err != nil || row.Key != "k-AAA" {
		t.Errorf("A's reads after the refused binding: %+v %v", row, err)
	}
	// An unbound read of the same table, on a connection that never named an Organization, sees nothing: row-level security
	// is on (this is what a pool handed to the store would have meant).
	var n int
	if err := app.QueryRow(`SELECT count(*) FROM caches`).Scan(&n); err != nil || n != 0 {
		t.Errorf("an unbound read as the restricted role saw %d rows (%v)", n, err)
	}
}

// The engine's reads that join the roster to the runs and leases, its heartbeat and its metrics, with row-level security on and
// the restricted role: they see the roster, and the heartbeat still refreshes a live Runner's last-seen.
func TestLeasingHeartbeatAndMetricsSeeTheRosterWithRowLevelSecurityOn(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	addr := testdb.New(t)
	clk := newClock()
	e := openMulti(t, addr, clk)
	run := create(t, e, linear, Trigger{Event: "manual"})
	app := appRole(t, e, addr)
	owner := e.db.DB
	e.db.DB = app // from here the engine is the restricted role
	t.Cleanup(func() { e.db.DB = owner })
	ctx := context.Background()

	r := RunnerInfo{ID: "rnr-rls", Name: "rls", Pool: DefaultPool}
	j, err := e.Lease(ctx, r, 0)
	if err != nil || j == nil || j.RunID != run {
		t.Fatalf("leasing as the restricted role: %+v %v", j, err)
	}
	live, err := e.wall.roster.Live(e.scope0(), 0)
	if err != nil || len(live) != 1 || live[0].ID != "rnr-rls" {
		t.Fatalf("the roster as the restricted role: %+v %v", live, err)
	}
	// The joins that name the roster see the Runner that holds the step.
	var seen int
	if err := e.rosterRead(func(rd rosterReader) error {
		cond, args := e.rosterJoin("o")
		return rd.QueryRow(`SELECT COUNT(*) FROM runners o WHERE `+cond+`o.last_seen >= 0`, args...).Scan(&seen)
	}); err != nil || seen != 1 {
		t.Errorf("the roster as the lease queries read it: %d %v", seen, err)
	}
	if why, _ := e.runnerWait(); why != "" && seen == 0 {
		t.Errorf("runnerWait found no runner: %q", why)
	}
	load, err := e.PoolLoads()
	if err != nil {
		t.Fatal(err)
	}
	online := 0
	for _, l := range load {
		online += l.Online
	}
	if online != 1 {
		t.Errorf("the pool load sees %d runners online, want 1: %+v", online, load)
	}
	// The heartbeat, after the interval, refreshes the roster's last-seen: a live Runner is not taken for gone.
	before := e.mustLastSeen(t, "rnr-rls")
	clk.Add(e.rosterInterval() + time.Second)
	if _, err := e.Heartbeat(j.LeaseID); err != nil {
		t.Fatal(err)
	}
	if after := e.mustLastSeen(t, "rnr-rls"); after <= before {
		t.Errorf("the heartbeat did not refresh last-seen under row-level security: %d then %d", before, after)
	}
}

func (e *Engine) mustLastSeen(t *testing.T, id string) int64 {
	t.Helper()
	list, err := e.wall.roster.List(e.scope0(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		if r.ID == id {
			return r.LastSeen
		}
	}
	t.Fatalf("runner %s is not in the roster", id)
	return 0
}

// After the contraction the roster's key is (base_id, id): the join of the lease query, which names the Organization, uses that
// key (an index scan on it, with seq scans off so that the small test table does not hide it); the join on the id alone cannot.
func TestTheLeaseQueryJoinUsesTheRostersKey(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("EXPLAIN of the key is PostgreSQL's: set " + testdb.EnvVar)
	}
	e := openMulti(t, testdb.New(t), newClock())
	plan := func(join string, args ...any) string {
		tx, err := e.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if _, err := tx.Exec(`SET LOCAL enable_seqscan = off`); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(`EXPLAIN SELECT s.run_id, o.last_seen FROM steps s JOIN runs ON runs.id = s.run_id LEFT JOIN runners o ON `+join+` WHERE s.status = 'queued'`, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out string
		for rows.Next() {
			var l string
			if err := rows.Scan(&l); err != nil {
				t.Fatal(err)
			}
			out += l + "\n"
		}
		return out
	}
	with := plan(`o.base_id = ? AND o.id = runs.runner`, string(e.scope0().ID()))
	if !strings.Contains(with, "runners_pkey") || !strings.Contains(with, "base_id") {
		t.Errorf("the lease query's join does not use the roster's key:\n%s", with)
	}
	t.Logf("plan with the Organization named:\n%s", with)
}
