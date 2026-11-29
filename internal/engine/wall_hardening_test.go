package engine

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Until the Flight tables carry an Organization, every call that hands out work refuses a Runner of any Organization but the
// default one, so that its Flights are never offered to another's Runner.
func TestEveryTakeRefusesARunnerOfAnotherOrganization(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	create(t, e, linear, Trigger{Event: "manual"})
	ctx := context.Background()
	targets := []string{"kind"}
	r := RunnerInfo{ID: "r", Name: "of B", Targets: targets, Scope: tb.b}
	calls := map[string]func() error{
		"Lease":       func() error { _, err := e.Lease(ctx, r, 0); return err },
		"LeaseDeploy": func() error { _, err := e.LeaseDeploy(ctx, r, targets, 0); return err },
		"LeaseVerify": func() error { _, err := e.LeaseVerify(ctx, r, targets, 0); return err },
		"TakeCommand": func() error { _, err := e.TakeCommand(ctx, r, targets, time.Millisecond); return err },
		"TakeInspect": func() error { _, err := e.TakeInspect(ctx, r, targets, time.Millisecond); return err },
	}
	for name, call := range calls {
		if err := call(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s for a Runner of another Organization: %v, want ErrInvalid", name, err)
		}
	}
	// The default Organization's Runner is served as before.
	if err := e.needOrganization(RunnerInfo{Scope: e.LiveScope()}); err != nil {
		t.Fatal(err)
	}
}

// A PostgreSQL pool that is not the pipelined driver would ignore the binding and run unbound: every way to begin a bound
// transaction or read refuses it.
func TestAPlainPoolIsRefusedWhereABindingIsNeeded(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("PostgreSQL only")
	}
	addr := testdb.New(t)
	e := openMulti(t, addr, newClock())
	tb := newTwoBases(t, e)
	plain, err := sql.Open("pgx", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { plain.Close() })
	owner := e.db.DB
	e.db.DB = plain
	t.Cleanup(func() { e.db.DB = owner })
	if _, err := e.beginFor(tb.a); !errors.Is(err, store.ErrNotBound) {
		t.Errorf("beginFor on a plain pool: %v", err)
	}
	conn := dbxConn{d: e.db}
	if _, err := conn.BeginBound(context.Background(), store.NewBinding(tb.a, 0)); !errors.Is(err, store.ErrNotBound) {
		t.Errorf("BeginBound on a plain pool: %v", err)
	}
	if _, err := conn.Bound(context.Background(), store.NewBinding(tb.a, 0)).Query(`SELECT 1`); !errors.Is(err, store.ErrNotBound) {
		t.Errorf("Bound read on a plain pool: %v", err)
	}
	var n int
	if err := e.readerFor(tb.a).QueryRow(`SELECT 1`).Scan(&n); !errors.Is(err, store.ErrNotBound) {
		t.Errorf("readerFor on a plain pool: %v", err)
	}
	if _, err := e.readerFor(tb.a).Query(`SELECT 1`); !errors.Is(err, store.ErrNotBound) {
		t.Errorf("readerFor on a plain pool: %v", err)
	}
}
