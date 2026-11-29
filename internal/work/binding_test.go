package work_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/work"
)

// A transaction acts for one Organization (docs/development/the-wall.md, "One binding per transaction"): the work store
// refuses a database that hands it a transaction bound to another, and does not write through it.
type otherDB struct {
	txDB
	to store.Scope
}

func (d otherDB) BeginTx(ctx context.Context, _ store.Scope) (work.Tx, error) {
	return d.txDB.BeginTx(ctx, d.to)
}

func TestAWorkTransactionBoundToAnotherOrganizationIsRefused(t *testing.T) {
	w := openWall(t)
	bad := work.New(otherDB{txDB{w.e.Database()}, w.b}, w.env)
	_, err := bad.Create(w.in(w.a), ada, work.NewItem{Scope: proj, Title: "smuggled"})
	if !errors.Is(err, store.ErrScopeConflict) {
		t.Fatalf("a create for A on a transaction bound to B: %v, want ErrScopeConflict", err)
	}
	// Nothing was written for either.
	for _, sc := range []store.Scope{w.a, w.b} {
		pg, err := w.s.List(w.in(sc), ada, work.ListOptions{Scope: &proj})
		if err != nil {
			t.Fatal(err)
		}
		if len(pg.Items) != 0 {
			t.Errorf("%d items in an Organization after the refused create", len(pg.Items))
		}
	}
}

// With no Organization the call has none to begin for.
func TestAWorkTransactionNeedsAnOrganization(t *testing.T) {
	w := openWall(t)
	if _, err := w.s.BeginTx(context.Background()); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("BeginTx with several Organizations on and none resolved: %v, want ErrNotFound", err)
	}
	tx, err := w.s.BeginTx(w.in(w.a))
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if tx.BoundScope() != w.a {
		t.Errorf("BoundScope = %v, want %v", tx.BoundScope(), w.a)
	}
}
