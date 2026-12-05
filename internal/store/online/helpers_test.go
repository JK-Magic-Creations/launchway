package online

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// pgDB gives a PostgreSQL database for one test, or skips: the helpers are PostgreSQL's (SQLite has no concurrent builds).
func pgDB(t *testing.T) *sql.DB {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("the online helpers are PostgreSQL's: set LAUNCHWAY_TEST_POSTGRES")
	}
	db, err := sql.Open("pgx", testdb.Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(12)
	t.Cleanup(func() { db.Close() })
	return db
}

func mustExec(t *testing.T, db *sql.DB, q string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), q, args...); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
}

func count(t *testing.T, db *sql.DB, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := db.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("%v\n%s", err, q)
	}
	return n
}
