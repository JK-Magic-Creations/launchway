package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A write by another server while a contraction runs is held back until it commits, then lands in the rebuilt table; it is never
// lost. The contraction is held, deterministically, after its copy is checked and before its table is dropped, and the other
// server's insert is seen waiting for a lock before the contraction goes on.
func TestAWriteDuringAContractionWaitsAndIsNotLost(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row locks are PostgreSQL's: set " + testdb.EnvVar)
	}
	// The table being rebuilt, and another table of the same group that is still waiting for its turn: both are closed to writers.
	t.Run("the table being rebuilt", func(t *testing.T) { writeDuringContraction(t, "work_scopes") })
	t.Run("a table of the group still to come", func(t *testing.T) { writeDuringContraction(t, "work_labels") })
}

func writeDuringContraction(t *testing.T, table string) {
	addr := testdb.New(t)
	e, err := engine.Open(engine.Options{Database: addr})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	env := e.StoreEnv()
	other, err := sql.Open("pgx", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	insert := func(db interface {
		Exec(string, ...any) (sql.Result, error)
	}, id string) error {
		if table == "work_labels" {
			_, err := db.Exec(`INSERT INTO work_labels(base_id, item_id, label) VALUES('bs_default',$1,'x')`, id)
			return err
		}
		_, err := db.Exec(`INSERT INTO work_scopes(base_id, scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES('bs_default','project',$1,$1,1,'{}',1)`, id)
		return err
	}
	col := map[string]string{"work_scopes": "scope_id", "work_labels": "item_id"}[table]
	if err := insert(other, "before"); err != nil {
		t.Fatal(err)
	}

	reached, release := make(chan struct{}), make(chan struct{})
	store.HoldRebuildAfterCopy(t, reached, release)
	done := make(chan error, 1)
	go func() { done <- env.ContractWorkKeys(context.Background(), 93) }()
	select {
	case <-reached:
	case err := <-done:
		t.Fatalf("the contraction ended before it was held: %v", err)
	case <-time.After(60 * time.Second):
		t.Fatal("the contraction never reached its hold")
	}

	wrote := make(chan error, 1)
	go func() { wrote <- insert(other, "during") }()
	// The insert must be waiting for a lock, not done.
	deadline := time.Now().Add(30 * time.Second)
	for {
		var waiting int
		if err := other.QueryRow(`SELECT COUNT(*) FROM pg_locks WHERE NOT granted`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		select {
		case err := <-wrote:
			close(release)
			<-done
			t.Fatalf("a write during the contraction was not held back (it ended with %v)", err)
		default:
		}
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("the write neither waited nor ended")
		}
		time.Sleep(20 * time.Millisecond)
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// It lands against the rebuilt table or fails cleanly: it is never accepted and then gone.
	werr := <-wrote
	var n int
	if err := other.QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE ` + col + ` = 'during'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if werr == nil && n != 1 {
		t.Fatalf("the write was accepted and is gone: %d rows", n)
	}
	if werr != nil && n != 0 {
		t.Fatalf("the write failed (%v) yet left %d rows", werr, n)
	}
	if err := other.QueryRow(`SELECT COUNT(*) FROM ` + table + ` WHERE ` + col + ` = 'before'`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the row from before: %d %v", n, err)
	}
	t.Logf("the write during the contraction: %v", werr)
}

// Row-level security that was on for a table is back, policy and force, the moment its contraction commits: another server must
// not serve the rebuilt table without it while the first waits to put it back. Where it was off, the contraction leaves it off.
func TestContractionPutsRowSecurityBackInTheSameTransactionButOnlyWhereItWasOn(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row-level security is PostgreSQL's: set " + testdb.EnvVar)
	}
	for _, on := range []bool{true, false} {
		name := "off before"
		if on {
			name = "on before"
		}
		t.Run(name, func(t *testing.T) {
			e, err := engine.Open(engine.Options{Database: testdb.New(t)})
			if err != nil {
				t.Fatal(err)
			}
			defer e.Close()
			env := e.StoreEnv()
			ctx := context.Background()
			if on {
				if err := env.EnsureRLS(ctx); err != nil {
					t.Fatal(err)
				}
			}
			// Only the contraction runs: no EnsureRLS after it.
			if err := env.ContractWorkKeys(ctx, 93); err != nil {
				t.Fatal(err)
			}
			state, err := env.RLSState(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, table := range []string{"work_scopes", "work_items", "work_labels", "work_comments", "work_time_entries"} {
				if state[table] != on {
					t.Errorf("%s: row-level security (forced, with the policy) is %v after the contraction, want %v", table, state[table], on)
				}
			}
		})
	}
}
