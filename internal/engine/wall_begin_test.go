package engine

import (
	"context"
	"testing"
	"time"
)

// A transaction bound to a context begins again, as every other one does, while the database is briefly gone, and gives up
// when its context ends.
func TestABoundTransactionBeginsAgainWhileTheDatabaseIsBrieflyGone(t *testing.T) {
	e, f, slept := faulty(t)
	f.setDown(true)
	waits := 0
	e.db.sleepFn = func(d time.Duration) {
		*slept += d
		if waits++; waits == 2 {
			f.setDown(false)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	tx, err := dbxConn{e.db}.BeginCtx(ctx)
	if err != nil {
		t.Fatalf("the transaction should have waited for the database: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if waits < 2 {
		t.Errorf("waited %d times", waits)
	}
	// With the database gone and the context ended, it stops at once.
	f.setDown(true)
	dead, stop := context.WithCancel(context.Background())
	stop()
	if _, err := (dbxConn{e.db}).BeginCtx(dead); err == nil {
		t.Error("a transaction began with an ended context and no database")
	}
}
