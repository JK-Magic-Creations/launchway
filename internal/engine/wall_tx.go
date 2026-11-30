package engine

import (
	"context"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Every transaction of the engine is begun for one Organization and stays bound to it (docs/development/the-wall.md,
// "One binding per transaction"). The Organization is a parameter of begin, so a transaction that acts for none cannot be
// made by accident; the few that act on tables no Organization owns say so by name (beginGlobal) and are listed in
// internal/archtest. On PostgreSQL the binding (app.base_id, for the transaction only) is sent with the transaction's first
// statement, in the same network exchange (internal/store/pgpipe), and a second Organization on the same transaction is
// store.ErrScopeConflict.

// beginFor begins a transaction bound to sc.
func (e *Engine) beginFor(sc store.Scope) (*txx, error) {
	if !sc.Valid() {
		return nil, store.ErrNotFound
	}
	return e.db.beginScoped(sc)
}

// beginGlobal begins a transaction on tables that belong to no Organization (the migration lock, the database's clock). It
// binds nothing, and is what it says: a statement of it that names a table an Organization owns sees no rows under row-level
// security. The sites that still act for the default Organization by name (beginFor(e.scope0())) are counted per file in
// internal/archtest (scope0Uses), a list that only shrinks.
func (e *Engine) beginGlobal() (*txx, error) { return e.db.Begin() }

// needPipelined refuses a PostgreSQL pool that is not the one that carries a transaction's Organization with its first statement:
// any other driver ignores the binding, and the statements would run unbound.
func (d *dbx) needPipelined() error {
	if !store.IsPipelined(d.DB) {
		return store.ErrNotBound
	}
	return nil
}

// beginScoped begins a transaction bound to sc. Nothing has run yet, so a passing failure is retried within the stall budget.
func (d *dbx) beginScoped(sc store.Scope) (*txx, error) {
	ctx := context.Background()
	if d.pg {
		if err := d.needPipelined(); err != nil {
			return nil, err
		}
		b := store.NewBinding(sc, 0)
		ctx = store.WithBinding(ctx, b)
	}
	rt := d.retrier(0, true)
	for {
		tx, err := d.DB.BeginTx(ctx, nil)
		if err == nil {
			return &txx{Tx: tx, pg: d.pg, scope: sc}, nil
		}
		if e := rt.next(err); e != nil {
			return nil, e
		}
	}
}

// BoundScope is the Organization the transaction was begun for.
func (t *txx) BoundScope() store.Scope { return t.scope }

// BoundScope is the Organization the transaction was begun for.
func (c txConn) BoundScope() store.Scope { return c.t.scope }

// BoundScope is the Organization the transaction was begun for.
func (c ctxTx) BoundScope() store.Scope { return c.scope }

// Bound is a Querier whose every statement is one complete transaction bound by b, sent as one batch (store.BoundConn).
func (c dbxConn) Bound(ctx context.Context, b store.Binding) store.Querier {
	if !c.d.pg || c.d.needPipelined() != nil {
		return store.Refusing()
	}
	return boundQuerier{boundReader{d: c.d, ctx: ctx, b: b}}
}

// BeginBound begins a transaction bound by b whose first statement carries the binding (store.BoundConn). It is bound to the
// context: the end of the context rolls it back and cuts its statements off.
func (c dbxConn) BeginBound(ctx context.Context, b store.Binding) (store.BoundTx, error) {
	if !c.d.pg {
		return nil, store.ErrNotBound
	}
	if err := c.d.needPipelined(); err != nil {
		return nil, err
	}
	open := store.WithBinding(ctx, b)
	rt := c.d.retrier(0, true)
	for {
		t, err := c.d.DB.BeginTx(open, nil)
		if err == nil {
			// Its statements run with ctx alone: the binding was sent once, with the first of them.
			return ctxTx{t: t, pg: true, ctx: ctx, scope: b.Scope()}, nil
		}
		if ctx.Err() != nil {
			return nil, err
		}
		if e := rt.next(err); e != nil {
			return nil, e
		}
	}
}

// boundReader runs reads on PostgreSQL, each statement as one transaction bound to an Organization in one round trip. A read
// that fails in passing is tried again within the stall budget, as a read on the database is, unless its context has ended.
type boundReader struct {
	d   *dbx
	ctx context.Context
	b   store.Binding
}

// boundReader is what the reads that join the roster run on (rosterReader), and, through boundQuerier, what the store reads on.
func (r boundReader) with() context.Context {
	return store.WithBinding(r.ctx, r.b)
}

func (r boundReader) Query(q string, a ...any) (*store.SQLRows, error) {
	q = rebind(true, q)
	defer timeStatement(q, time.Now())
	rt := r.d.retrier(0, true)
	for {
		rows, err := r.d.DB.QueryContext(r.with(), q, a...)
		if err == nil {
			return rows, nil
		}
		if r.ctx.Err() != nil {
			return nil, err
		}
		if e := rt.next(err); e != nil {
			return nil, e
		}
	}
}

func (r boundReader) QueryRow(q string, a ...any) *rowx {
	q = rebind(true, q)
	run := func() *store.SQLRow {
		defer timeStatement(q, time.Now())
		return r.d.DB.QueryRowContext(r.with(), q, a...)
	}
	return &rowx{row: run(), run: run, d: r.d}
}

// boundQuerier is boundReader as the store's Querier: a read never writes.
type boundQuerier struct{ boundReader }

func (boundQuerier) Exec(string, ...any) (store.SQLResult, error) { return nil, store.ErrReadWrites }
func (q boundQuerier) QueryRow(s string, a ...any) store.Row      { return q.boundReader.QueryRow(s, a...) }

// readerFor is the reader for the reads of a call that joins the roster to the Flight engine's tables, for sc.
func (e *Engine) readerFor(sc store.Scope) rosterReader {
	if e.db.pg && e.db.needPipelined() != nil {
		return refusedReader{}
	}
	return boundReader{d: e.db, ctx: context.Background(), b: store.NewBinding(sc, 0)}
}

// artifactTxFor is artifactTx for a transaction bound to the Organization sc, for work that touches that Organization's
// own tables (its caches): one transaction acts for one Organization.
func (e *Engine) artifactTxFor(sc store.Scope, fn func(tx *txx, now int64) error) error {
	return e.db.retryTx(maxAttempts, false, func() error {
		unlock := e.writeLock()
		defer unlock()
		tx, err := e.beginFor(sc)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err := fn(tx, e.now().UnixMilli()); err != nil {
			return err
		}
		return tx.Commit()
	})
}

// refusedReader is the reader of a PostgreSQL pool that cannot carry an Organization's binding: it runs nothing.
type refusedReader struct{}

func (refusedReader) Query(string, ...any) (*store.SQLRows, error) { return nil, store.ErrNotBound }
func (refusedReader) QueryRow(string, ...any) *rowx                { return &rowx{err: store.ErrNotBound} }
