package store_test

import (
	"context"
	"database/sql"
	"strings"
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

// insertSQL is the insert a writer makes into one of the two tables the test uses.
func insertSQL(table string) string {
	if table == "work_labels" {
		return `INSERT INTO work_labels(base_id, item_id, label) VALUES('bs_default',$1,'x')`
	}
	return `INSERT INTO work_scopes(base_id, scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES('bs_default','project',$1,$1,1,'{}',1)`
}

func writeDuringContraction(t *testing.T, table string) {
	addr := testdb.AsOwner(testdb.New(t)) // the rebuild changes tables: the owner's work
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
		_, err := db.Exec(insertSQL(table), id)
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

	// The writer has a connection of its own, so that what it waits for can be told from any other session of the server.
	writer, err := other.Conn(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	var pid int
	if err := writer.QueryRowContext(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	wrote := make(chan error, 1)
	go func() {
		_, err := writer.ExecContext(context.Background(), insertSQL(table), "during")
		wrote <- err
	}()
	// The insert must be waiting for a lock, not done.
	deadline := time.Now().Add(30 * time.Second)
	for {
		var waiting int
		if err := other.QueryRow(`SELECT COUNT(*) FROM pg_locks WHERE NOT granted AND pid = $1`, pid).Scan(&waiting); err != nil {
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
			e, err := engine.Open(engine.Options{Database: testdb.AsOwner(testdb.New(t))})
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

// A long-running transaction that holds a lock on a table of the group cannot stall the contraction for good: each try waits a
// bounded time, a few tries are made, and the error says what to do. Nothing is changed when it gives up, and the contraction goes
// through once the transaction ends.
func TestAContractionGivesUpWithAClearErrorWhenALongTransactionHoldsALock(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("row locks are PostgreSQL's: set " + testdb.EnvVar)
	}
	addr := testdb.AsOwner(testdb.New(t)) // the rebuild changes tables: the owner's work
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
	blocker, err := other.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Rollback()
	if _, err := blocker.Exec(`INSERT INTO work_scopes(base_id, scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES('bs_default','project','held','H',1,'{}',1)`); err != nil {
		t.Fatal(err)
	}

	tries := 0
	store.LowerContractLocks(t, 150*time.Millisecond, 3, func(n int) { tries = n })
	err = env.ContractWorkKeys(context.Background(), 93)
	if err == nil || !strings.Contains(err.Error(), "end that transaction") || tries != 3 {
		t.Fatalf("after %d tries: %v", tries, err)
	}
	if ok, _ := env.WorkKeysAreComposite(); ok {
		t.Error("the contraction that gave up was recorded")
	}

	// The transaction ends between two tries: the second goes through.
	store.LowerContractLocks(t, 150*time.Millisecond, 3, func(n int) {
		if n == 2 {
			_ = blocker.Rollback()
		}
	})
	if err := env.ContractWorkKeys(context.Background(), 93); err != nil {
		t.Fatalf("the contraction after the transaction ended: %v", err)
	}
	if ok, _ := env.WorkKeysAreComposite(); !ok {
		t.Error("the contraction was not recorded")
	}
}

// The error of the column check names the table list of its own group.
func TestTheColumnCheckNamesTheGroupsOwnList(t *testing.T) {
	e, err := engine.Open(engine.Options{Database: testdb.AsOwner(testdb.New(t))})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	err = store.CheckColumnsOfAShortenedWorkList(e.StoreEnv())
	if err == nil || !strings.Contains(err.Error(), "add them to contractWorkTables") {
		t.Fatalf("%v", err)
	}
}
