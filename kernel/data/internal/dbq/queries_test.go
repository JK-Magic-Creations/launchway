package dbq_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/internal/dbq"
)

// ownerQueries returns the generated queries on a migrated database, as the owner login that migrates.
func ownerQueries(t *testing.T) (*dbq.Queries, *pgxpool.Pool) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), testlib.OwnerURL(t, testlib.DatabaseURL(t)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return dbq.New(pool), pool
}

func TestLedgerQueriesRunAgainstTheLedger(t *testing.T) {
	q, pool := ownerQueries(t)
	ctx := t.Context()
	has, err := q.LedgerExists(ctx)
	if err != nil || !has {
		t.Fatalf("ledger exists: %v, %v", has, err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	err = q.InsertApplied(ctx, dbq.InsertAppliedParams{ID: id, Source: "probe", Version: 1, Name: "first",
		Checksum: "0000000000000000000000000000000000000000000000000000000000000000", IsTransactional: true})
	if err != nil {
		t.Fatal(err)
	}
	rows, err := q.ListApplied(ctx)
	if err != nil || len(rows) != 2 || rows[0].Source != "kernel" {
		t.Fatalf("list: %v, %v", rows, err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if rerr := tx.Rollback(context.WithoutCancel(ctx)); rerr != nil {
			t.Error(rerr)
		}
	}()
	if has, err = q.WithTx(tx).LedgerExists(ctx); err != nil || !has {
		t.Fatalf("in a transaction: %v, %v", has, err)
	}
}

func TestSessionQueriesRunAgainstTheCatalogue(t *testing.T) {
	q, _ := ownerQueries(t)
	ctx := t.Context()
	who, err := q.SessionLogin(ctx)
	if err != nil || who.Login != testlib.OwnerLogin || who.IsSuperuser {
		t.Fatalf("session login: %+v, %v", who, err)
	}
	bad, err := q.IsIndexInvalid(ctx, dbq.IsIndexInvalidParams{SchemaName: "kernel", IndexName: "schema_migrations_pkey"})
	if err != nil || bad {
		t.Fatalf("invalid index: %v, %v", bad, err)
	}
	facts, err := q.LoginFacts(ctx, dbq.LoginFactsParams{ListedFunctions: []string{}, ListedSettings: []string{}})
	if err != nil || !facts.OwnsRelations || facts.IsSuperuser {
		t.Fatalf("facts: %+v, %v", facts, err)
	}
	locked, err := q.TryLockMigrations(ctx, 7)
	if err != nil || !locked {
		t.Fatalf("lock: %v, %v", locked, err)
	}
	if err = q.UnlockMigrations(ctx, 7); err != nil {
		t.Fatal(err)
	}
}
