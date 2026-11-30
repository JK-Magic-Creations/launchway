package store

import (
	"database/sql"
	"sort"
)

// LockKeys takes, inside the caller's PostgreSQL transaction, a transaction-scoped advisory lock for each key, in one
// fixed order so two callers that share keys cannot wait on each other. A rule of the form "at most N" that counts rows and then inserts
// takes its keys first: the write lock of the engine does nothing on PostgreSQL. The locks end with the transaction.
func LockKeys(tx interface {
	Exec(q string, args ...any) (sql.Result, error)
}, keys ...string) error {
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	for _, k := range sorted {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(hashtext(?))`, k); err != nil {
			return err
		}
	}
	return nil
}
