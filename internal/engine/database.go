package engine

import (
	"context"
	"database/sql"

	"github.com/jk-magic-creations/launchway/internal/keyring"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Database is the engine's database as other packages (the forge's store)
// use it: the same connection pool, the same migrations, and queries written
// with ? placeholders for both SQLite and PostgreSQL. The engine still owns
// the schema; a package that keeps tables here adds a migration and a marker
// to this package.
type Database struct {
	d *dbx
	e *Engine
}

// Database returns the engine's database.
func (e *Engine) Database() *Database { return &Database{d: e.db, e: e} }

// ForgeRows is the store of the Git hosting core (internal/store).
func (db *Database) ForgeRows() *store.Forge { return db.e.ForgeRows() }

// PullRows is the store of pull requests (internal/store).
func (db *Database) PullRows() *store.Pulls { return db.e.PullRows() }

// LiveScope is the Organization the server itself runs on (Engine.LiveScope).
func (db *Database) LiveScope() store.Scope { return db.e.LiveScope() }

// ScopeOf is the Organization the work of ctx is for (Engine.ScopeOf).
func (db *Database) ScopeOf(ctx context.Context) store.Scope { return db.e.ScopeOf(ctx) }

// KeyStore is where the keyring keeps the data keys and the Organizations' key-encryption keys (internal/store).
func (db *Database) KeyStore() keyring.KeyStore { return keyStore{db.e.wall.keys} }

// SQL is the underlying handle, for stores that take a *sql.DB (the database
// blob store).
func (db *Database) SQL() *sql.DB { return db.d.DB } //nolint:staticcheck // the field is the handle

// WriteLock takes the engine's SQLite write lock (a no-op on PostgreSQL), so
// writers inside this process queue instead of failing with "database is
// locked".
func (db *Database) WriteLock() func() { return db.e.writeLock() }

// Postgres reports whether the database is PostgreSQL.
func (db *Database) Postgres() bool { return db.d.pg }

// Exec runs a statement.
func (db *Database) Exec(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return db.d.ExecContext(ctx, rebind(db.d.pg, q), a...)
}

// Query runs a query.
func (db *Database) Query(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return db.d.QueryContext(ctx, rebind(db.d.pg, q), a...)
}

// QueryRow runs a query that returns at most one row.
func (db *Database) QueryRow(ctx context.Context, q string, a ...any) *sql.Row {
	return db.d.QueryRowContext(ctx, rebind(db.d.pg, q), a...)
}

// Tx is a transaction.
type Tx struct {
	t     *sql.Tx
	pg    bool
	scope store.Scope // the Organization it was begun for (BeginFor); the zero Scope for an unbound one (Begin)
}

// BoundScope is the Organization the transaction was begun for: the zero Scope for one that acts for none (Begin).
func (t *Tx) BoundScope() store.Scope { return t.scope }

// BeginFor starts a transaction bound to one Organization and for it alone: on PostgreSQL the setting that row-level security
// reads (app.base_id, for this transaction only) is sent with its first statement, in the same exchange (internal/store/pgpipe).
// A pool that cannot carry it is refused (store.ErrNotBound), never run unbound; an Organization that is not valid is
// store.ErrNotFound. It is how a package that keeps tables behind the wall begins its transactions.
func (db *Database) BeginFor(ctx context.Context, sc store.Scope) (*Tx, error) {
	if !sc.Valid() {
		return nil, store.ErrNotFound
	}
	if db.d.pg {
		if err := db.d.needPipelined(); err != nil {
			return nil, err
		}
		ctx = store.WithBinding(ctx, store.NewBinding(sc, 0))
	}
	tx, err := db.d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{t: tx, pg: db.d.pg, scope: sc}, nil
}

// Begin starts a transaction. On SQLite it takes the write lock at once, so
// a transaction never fails half-way because another committed first.
func (db *Database) Begin(ctx context.Context) (*Tx, error) {
	tx, err := db.d.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &Tx{t: tx, pg: db.d.pg}, nil
}

// Exec runs a statement in the transaction.
func (t *Tx) Exec(ctx context.Context, q string, a ...any) (sql.Result, error) {
	return t.t.ExecContext(ctx, rebind(t.pg, q), a...)
}

// Query runs a query in the transaction.
func (t *Tx) Query(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	return t.t.QueryContext(ctx, rebind(t.pg, q), a...)
}

// QueryRow runs a query that returns at most one row.
func (t *Tx) QueryRow(ctx context.Context, q string, a ...any) *sql.Row {
	return t.t.QueryRowContext(ctx, rebind(t.pg, q), a...)
}

// Commit commits the transaction.
func (t *Tx) Commit() error { return t.t.Commit() }

// Rollback abandons it; harmless after Commit.
func (t *Tx) Rollback() error { return t.t.Rollback() }

// IsConflict reports whether err means another transaction got there first
// (a unique violation, a serialisation failure, a deadlock), so the work
// should be retried against fresh state.
func IsConflict(err error) bool { return isConflict(err) }

// BaseIDs lists every Organization, whatever its status.
func (db *Database) BaseIDs(ctx context.Context) ([]string, error) {
	bs, err := db.e.wall.registry.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(bs))
	for _, b := range bs {
		out = append(out, string(b.ID))
	}
	return out, nil
}

// InBase runs fn with a handle whose statements see only one Organization's rows: on PostgreSQL one transaction that
// sets app.base_id for itself (so that the wall's row-level security binds the application's role), and on SQLite the
// database itself (the statements carry the Organization's predicate).
func (db *Database) InBase(ctx context.Context, base string, fn func(keyring.DB) error) error {
	if base == "" || !db.d.pg {
		return fn(db)
	}
	if err := db.d.needPipelined(); err != nil {
		return err
	}
	raw, err := db.d.BeginTx(store.WithBinding(ctx, store.NewBindingForID(base)), nil)
	if err != nil {
		return err
	}
	tx := &Tx{t: raw, pg: true}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
