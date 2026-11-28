package engine

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway/internal/keyring"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Inspected is a database opened for reading by a tool (`launchway doctor`)
// without starting an engine and without migrating: the schema is whatever
// the last server left. Queries are written with ? placeholders.
type Inspected struct{ d *dbx }

// OpenInspected opens the database at addr, as InspectDatabase does, and
// keeps it open until Close.
func OpenInspected(addr string, wait time.Duration) (*Inspected, error) {
	var d *dbx
	if isPostgres(addr) {
		db, err := sql.Open("pgx", withApplicationName(addr))
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(2)
		d = &dbx{DB: db, pg: true, dsn: addr}
	} else {
		q := url.Values{}
		q.Add("_pragma", "busy_timeout(10000)")
		db, err := sql.Open("sqlite", "file:"+addr+"?"+q.Encode())
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(1)
		d = &dbx{DB: db}
	}
	if err := connect(d, wait, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("connecting to the database: %w", err)
	}
	return &Inspected{d}, nil
}

// Close closes the database.
func (i *Inspected) Close() error { return i.d.Close() }

// Exec runs a statement.
func (i *Inspected) Exec(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return i.d.ExecContext(ctx, rebind(i.d.pg, q), a...)
}

// Query runs a query.
func (i *Inspected) Query(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return i.d.QueryContext(ctx, rebind(i.d.pg, q), a...)
}

// QueryRow runs a query that returns at most one row.
func (i *Inspected) QueryRow(ctx context.Context, q string, a ...any) *sql.Row {
	return i.d.QueryRowContext(ctx, rebind(i.d.pg, q), a...)
}

// WriteLock is a no-op: nothing else in this process writes.
func (i *Inspected) WriteLock() func() { return func() {} }

// Postgres reports whether the database is PostgreSQL.
func (i *Inspected) Postgres() bool { return i.d.pg }

// KeyStore is where the keyring's data keys are read from, on the database as it is.
func (i *Inspected) KeyStore() keyring.KeyStore {
	env := &store.Env{DB: dbxConn{i.d}, PG: i.d.pg}
	k := store.NewKeys(env, store.NewRegistry(env, false))
	k.Schema = func() int {
		var v string
		var n int
		if err := i.d.QueryRow(`SELECT value FROM meta WHERE key = ?`, "schema_version").Scan(&v); err == nil {
			n, _ = strconv.Atoi(v)
		}
		return n
	}
	return keyStore{k}
}

// BaseIDs lists the Organizations, as far as this database has them.
func (i *Inspected) BaseIDs(ctx context.Context) ([]string, error) {
	env := &store.Env{DB: dbxConn{i.d}, PG: i.d.pg}
	bs, err := store.NewRegistry(env, false).List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, string(b.ID))
	}
	return out, nil
}

// InBase is the database itself: the doctor reads as the owner and says what it finds.
func (i *Inspected) InBase(_ context.Context, _ string, fn func(keyring.DB) error) error {
	return fn(i)
}
