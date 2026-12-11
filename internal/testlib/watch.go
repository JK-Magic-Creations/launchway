package testlib

import (
	"context"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/walldb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// Watcher looks at what the other sessions of one test database are doing, as the test server's superuser: the owner and the
// application login see no state or wait of a session that is not theirs. A test uses it to know that a statement is held up by
// a lock, or that the pool has ended an idle transaction, instead of guessing from a pause.
type Watcher struct {
	t testing.TB
	h data.DBTX
}

// Watch is a Watcher of the database at appURL.
func Watch(t testing.TB, appURL string) *Watcher {
	t.Helper()
	return &Watcher{t: t, h: administratorHandle(t, appURL)}
}

// LockWaiting says whether some session is waiting for a lock right now.
func (w *Watcher) LockWaiting(ctx context.Context) bool {
	w.t.Helper()
	doc, err := walldb.New(w.h).LockWaiters(ctx)
	if err != nil {
		w.t.Fatalf("testlib: look for a waiting session: %v", err)
	}
	return !strings.Contains(doc, "<waiting>0</waiting>")
}

// IdleInTransaction says whether some session sits idle inside an open transaction right now.
func (w *Watcher) IdleInTransaction(ctx context.Context) bool {
	w.t.Helper()
	doc, err := walldb.New(w.h).IdleInTransaction(ctx)
	if err != nil {
		w.t.Fatalf("testlib: look for idle transactions: %v", err)
	}
	return !strings.Contains(doc, "<idle>0</idle>")
}

// RowVersions is the version stamp of every row of schema.table, in one text. It differs between two looks when a statement wrote a
// row in between, even one that gave a column the value it had.
func (w *Watcher) RowVersions(ctx context.Context, schema, table string) string {
	w.t.Helper()
	doc, err := walldb.New(w.h).RowVersions(ctx, walldb.RowVersionsParams{SchemaName: schema, TableName: table})
	if err != nil {
		w.t.Fatalf("testlib: read the row versions of %s.%s: %v", schema, table, err)
	}
	return doc
}
