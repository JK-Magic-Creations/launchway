package engine

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The database other packages use begins every transaction for one Organization (Database.BeginFor), as the engine's own do:
// the Organization is a parameter, the transaction says which it is bound to, and on PostgreSQL the setting travels with its
// first statement.
func TestDatabaseBeginForBindsOneOrganization(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	ctx := context.Background()
	db := e.Database()
	tx, err := db.BeginFor(ctx, tb.a)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if tx.BoundScope() != tb.a {
		t.Errorf("BoundScope = %v, want %v", tx.BoundScope(), tb.a)
	}
	if db.Postgres() {
		var got string
		if err := tx.QueryRow(ctx, `SELECT current_setting('app.base_id', true)`).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != string(tb.a.ID()) {
			t.Errorf("app.base_id = %q, want %q", got, tb.a.ID())
		}
	}
	if _, err := db.BeginFor(ctx, store.Scope{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("BeginFor with no Organization: %v, want ErrNotFound", err)
	}
}

// A PostgreSQL pool that cannot carry the binding is refused, never run unbound.
func TestDatabaseBeginForRefusesAPlainPool(t *testing.T) {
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
	if _, err := e.Database().BeginFor(context.Background(), tb.a); !errors.Is(err, store.ErrNotBound) {
		t.Errorf("BeginFor on a plain pool: %v, want ErrNotBound", err)
	}
}
