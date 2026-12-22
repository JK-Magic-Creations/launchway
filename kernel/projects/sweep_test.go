package projects_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The looks owed are found by the prefix of their names, whatever collation the database gives a text: a range of names would be
// empty, silently, with one that ignores punctuation.
func TestTheLooksOwedAreFoundWhateverCollationTheDatabaseHas(t *testing.T) {
	w := newWorld(t)
	testlib.ChangeTriggers(t, w.cell.appURL, testlib.SweepNamesLinguistic)
	orgs := []uuid.UUID{uuid.MustParse("00000000-0000-7000-8000-000000000001"), uuid.MustParse("7fffffff-0000-7000-8000-000000000002"), uuid.MustParse("ffffffff-0000-7000-8000-000000000003")}
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		for _, o := range orgs {
			if err := w.svc.Owe(ctx, tx, "graph-resweep", o, "build-a", time.Now()); err != nil {
				return err
			}
		}
		return nil
	})
	var all, rest []uuid.UUID
	w.must(w.a, func(ctx context.Context, tx tenancy.Tx) (err error) {
		if all, err = w.svc.Owed(ctx, tx, "graph-resweep", uuid.Nil, 10); err != nil {
			return err
		}
		rest, err = w.svc.Owed(ctx, tx, "graph-resweep", orgs[0], 10)
		return err
	})
	if !slices.Equal(all, orgs) || !slices.Equal(rest, orgs[1:]) {
		t.Errorf("owed %v and after the first %v, want %v", all, rest, orgs)
	}
}
