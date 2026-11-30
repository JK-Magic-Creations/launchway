package store

import "errors"

// ErrScopeConflict says a transaction was asked to act for an Organization other than the one it was bound to when it began.
// One transaction acts for one Organization; the second request is a programming error and fails loudly, because quietly
// carrying on would read or write the first Organization's rows under the second's name (or, with row-level security, nothing).
var ErrScopeConflict = errors.New("this transaction is already bound to another Organization")

// ScopedTx is a transaction the caller began, bound to one Organization when it began (BoundTx). Only Bind makes one, and it
// takes a BoundTx, never a connection pool and never a transaction that was begun without an Organization: neither compiles.
// The caller owns the transaction: it begins (bound), locks (the SQLite write lock) and commits it.
type ScopedTx struct {
	q  Querier
	sc Scope
}

// Scope is the Organization the transaction acts for.
func (t *ScopedTx) Scope() Scope { return t.sc }

// Bind gives the store's view of a transaction that was begun bound to an Organization: held is what the caller got from an
// earlier Bind of the same transaction (nil: none yet). It is idempotent for the same Scope and ErrScopeConflict for another.
// It sends nothing: the transaction carried the setting from its own first statement (BoundConn.BeginBound), on PostgreSQL
// whether or not row-level security is on yet, so that a server turning it on cannot find an old transaction unbound.
func (e *Env) Bind(tx BoundTx, sc Scope, held *ScopedTx) (*ScopedTx, error) {
	if !sc.Valid() {
		return nil, ErrNotFound
	}
	if tx.BoundScope() != sc || (held != nil && held.sc != sc) {
		return nil, ErrScopeConflict
	}
	if held != nil {
		return held, nil
	}
	return &ScopedTx{q: tx, sc: sc}, nil
}

// In gives the store's Q on a bound transaction, for the one case Do cannot serve: work that belongs in the same transaction
// as statements of tables that have not moved yet (a cache entry is charged and a lease checked in one transaction until the
// Flight engine moves). The statements run through it say base_id as they do under Do.
func (e *Env) In(t *ScopedTx) *Q { return &Q{Querier: t.q, scope: t.sc, pg: e.PG} }

// changed says whether a statement changed at least one row.
func changed(res interface{ RowsAffected() (int64, error) }, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
