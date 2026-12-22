package testlib

import (
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
)

// The Watcher sees a session that sits idle inside a transaction while it is open and not after it ends, sees no session waiting
// for a lock when none is, and reads the version stamps of a table's rows.
func TestTheWatcherSeesAnIdleTransactionOnlyWhileItIsOpen(t *testing.T) {
	url := DatabaseURL(t, fixture.Source())
	watch := Watch(t, url)
	if watch.IdleInTransaction(t.Context()) || watch.LockWaiting(t.Context()) || watch.LockWaiters(t.Context()) != 0 {
		t.Fatal("the watcher sees a session in a quiet database")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if !watch.IdleInTransaction(t.Context()) {
		t.Error("the watcher does not see the open transaction")
	}
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if watch.IdleInTransaction(t.Context()) {
		t.Error("the watcher sees a transaction that ended")
	}
	if first, second := watch.RowVersions(t.Context(), "kernel", "organizations"), watch.RowVersions(t.Context(), "kernel", "organizations"); first != second {
		t.Errorf("the row versions of a table nobody writes changed: %q, then %q", first, second)
	}
}
