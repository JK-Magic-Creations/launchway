package engine

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// PostgreSQL, as the restricted role (not the owner, no BYPASSRLS), with row-level security on. A transaction a caller begins
// and hands to the store is bound to its Organization when the store first uses it, whatever this process did about row-level
// security; a second Organization on the same transaction is refused loudly; and a connection pool cannot be handed over at all
// (store.Env.Bind takes a BoundTx, so passing a pool, or a transaction begun for no Organization, does not compile).
func TestABoundTransactionSeesItsOrganizationAndRefusesAnotherAsTheRestrictedRole(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	addr := testdb.New(t)
	e := openMultiRLS(t, addr, newClock())
	tb := newTwoBases(t, e)
	fillRunnersCaches(t, e, tb.a, "AAA")
	fillRunnersCaches(t, e, tb.b, "BBB")
	app := appRole(t, e, addr)
	// An Env of its own that never enabled row-level security: the setting is set whether or not it did.
	env := &store.Env{DB: store.SQLConn{DB: app, PG: true}, PG: true}
	if role, err := env.CheckRole(context.Background()); err != nil || !role.Restricted {
		t.Fatalf("the application role is not bound by the wall: %+v %v", role, err)
	}
	// The transaction is begun for A: the binding travels with its first statement, and the store's view of it is made without
	// sending anything.
	tx, err := env.DB.(store.BoundConn).BeginBound(context.Background(), store.NewBinding(tb.a, 0))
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
	// The first binding of a transaction already begun for A, asked for B, is refused too (nothing is held yet).
	if _, err := env.Bind(tx, tb.b, nil); !errors.Is(err, store.ErrScopeConflict) {
		t.Errorf("a first binding for another Organization than the transaction was begun for: %v, want ErrScopeConflict", err)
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
	e := openMultiRLS(t, addr, clk)
	run := create(t, e, linear, Trigger{Event: "manual"})
	app := appRole(t, e, addr)
	owner := e.db.DB
	e.db.DB = app // from here the engine is the restricted role
	t.Cleanup(func() { e.db.DB = owner })
	ctx := context.Background()

	r := RunnerInfo{Scope: testScope, ID: "rnr-rls", Name: "rls", Pool: DefaultPool}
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
	if err := e.rosterRead(e.LiveScope(), func(rd rosterReader) error {
		cond, args := e.rosterJoin(e.LiveScope(), "o")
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
	if _, err := e.Heartbeat(e.LiveScope(), j.LeaseID); err != nil {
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

// Row-level security is installed one way by any engine that opens the database with several Organizations on (a maintenance
// command included), and it binds every role. A server that is itself in single-Organization mode, running as the restricted
// role against such a database, must still see the roster and lease correctly: the run a live runner holds is not taken by
// another, and the roster lists the runner. (A mode switch decided from this server's setting would see 0 rows.)
func TestASingleOrganizationServerAsTheRestrictedRoleLeasesCorrectlyOnADatabaseWithRowLevelSecurity(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	addr := testdb.New(t)
	clk := newClock()
	multi := openMultiRLS(t, addr, clk) // installs the wall
	state, err := multi.StoreEnv().RLSState(context.Background())
	if err != nil || !state["runners"] {
		t.Fatalf("row-level security is not on the roster: %v %v", state["runners"], err)
	}
	single := mustOpenAs(t, addr, clk, 0, &syncBuffer{}) // single-Organization mode, as the owner for the migrations
	if single.wall.registry.Multi() {
		t.Fatal("the second server is not in single-Organization mode")
	}
	run := create(t, single, linear, Trigger{Event: "manual"})
	app := appRole(t, multi, addr)
	owner := single.db.DB
	single.db.DB = app // from here the server is the restricted role
	t.Cleanup(func() { single.db.DB = owner })
	ctx := context.Background()

	r1, r2 := RunnerInfo{Scope: testScope, ID: "rnr-1", Name: "one", Pool: DefaultPool}, RunnerInfo{Scope: testScope, ID: "rnr-2", Name: "two", Pool: DefaultPool}
	j, err := single.Lease(ctx, r1, 0)
	if err != nil || j == nil || j.RunID != run {
		t.Fatalf("the first runner leases as the restricted role: %+v %v", j, err)
	}
	if _, err := single.Start(single.LiveScope(), j.LeaseID); err != nil {
		t.Fatal(err)
	}
	ok(t, single, j, nil)
	// The run is held by a live runner, whose roster row the server must see: a second runner is given nothing of it.
	if j2, err := single.Lease(ctx, r2, 0); err != nil || j2 != nil {
		t.Errorf("a second runner was given a step of a run a live runner holds (%+v %v): the roster looked empty", j2, err)
	}
	if live, err := single.wall.roster.Live(single.scope0(), 0); err != nil || len(live) != 2 {
		t.Errorf("the roster as the restricted role in single-Organization mode: %+v %v", live, err)
	}
	// The first runner carries on with its own run.
	if j3, err := single.Lease(ctx, r1, 0); err != nil || j3 == nil || j3.RunID != run {
		t.Errorf("the holder's next step: %+v %v", j3, err)
	}
}
