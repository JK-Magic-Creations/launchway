package store

import (
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"
)

// ErrLockBusy says a lock of LockKeys was not got in LockWait: another request holds it. The caller answers with a conflict
// the client may try again, not with a failure.
var ErrLockBusy = errors.New("another request holds the lock for this")

// LockWait is how long LockKeys, and the statements after it in the transaction, wait for a lock (a test lowers it).
var LockWait = 5 * time.Second

// LockKeys takes, inside the caller's PostgreSQL transaction, a transaction-scoped advisory lock for each key, in one fixed
// order so two callers that share keys cannot wait on each other. A rule of the form "at most N" that counts rows and then
// inserts takes its keys first: the write lock of the engine does nothing on PostgreSQL. The locks end with the transaction.
// A key is hashed into the second number of the class LockClassKeyed, so no text, whoever chooses it, equals a fixed lock
// (see locks.go). The wait is bounded (LockWait): a lock that is not got is ErrLockBusy.
func LockKeys(tx interface {
	Exec(q string, args ...any) (sql.Result, error)
}, keys ...string) error {
	if _, err := tx.Exec(`SET LOCAL lock_timeout = ` + strconv.FormatInt(LockWait.Milliseconds(), 10)); err != nil {
		return err
	}
	sorted := append([]string(nil), keys...)
	sortStrings(sorted)
	for _, k := range sorted {
		if _, err := tx.Exec(`SELECT pg_advisory_xact_lock(`+strconv.Itoa(LockClassKeyed)+`, hashtext(?))`, k); err != nil {
			if isLockTimeout(err) || strings.Contains(err.Error(), "55P03") {
				return ErrLockBusy
			}
			return err
		}
	}
	return nil
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
