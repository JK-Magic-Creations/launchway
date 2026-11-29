package store

// In gives the store's Q on a transaction (or connection) that the caller already holds, for the one case Do cannot
// serve: work that belongs in the same transaction as statements of tables that have not moved yet (a cache entry is
// charged and a lease checked in one transaction until the Flight engine moves, stage S2). The Scope is the one the
// caller was given, never made here, and the statements run through it say base_id as they do under Do. On PostgreSQL
// with several Organizations on, it begins by setting app.base_id for the transaction, as Do does.
//
// The caller owns the transaction: it begins, locks (the SQLite write lock) and commits it.
func (e *Env) In(tx Querier, sc Scope) (*Q, error) {
	if !sc.Valid() {
		return nil, ErrNotFound
	}
	if e.PG && e.rlsOn.Load() {
		if _, err := tx.Exec(`SELECT set_config('app.base_id', ?, true)`, string(sc.id)); err != nil {
			return nil, err
		}
	}
	return &Q{Querier: tx, scope: sc, pg: e.PG}, nil
}

// changed says whether a statement changed at least one row.
func changed(res interface{ RowsAffected() (int64, error) }, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
