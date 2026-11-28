package store

import "database/sql"

// SweepFacts says, in one statement, whether any step is queued and which runners hold a lease. The lease sweep uses
// it to skip its work when nothing waits and to wake idle Stations first.
func SweepFacts(q Queryer) (busy map[string]bool, queued bool, err error) {
	rows, err := q.Query(`SELECT DISTINCT l.runner FROM (SELECT 1 AS one) x LEFT JOIN leases l ON 1 = 1
		WHERE EXISTS (SELECT 1 FROM steps WHERE status = 'queued')`)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	busy = map[string]bool{}
	for rows.Next() {
		queued = true
		var id sql.NullString
		if rows.Scan(&id) == nil && id.Valid {
			busy[id.String] = true
		}
	}
	return busy, queued, rows.Err()
}
