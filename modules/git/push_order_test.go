package git

import (
	"context"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// The pushes of an Organization are numbered one after another, each in the unit that records it, on one row that the unit holds until it
// commits: the numbers never repeat and never go back, whatever clock the server has, and another Organization counts for itself.
func TestPushesAreNumberedInTheOrderTheirUnitsCommit(t *testing.T) {
	man := Module{}.Manifest()
	cell, _ := wall.NewCellAt(t, wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "push-order")
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(Name, man.Records...); err != nil {
		t.Fatal(err)
	}
	units := worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)}
	var h Hosting
	ids := [2]string{strings.Repeat("0", 64), strings.Repeat("a", 64)}
	next := func(t *testing.T) int64 {
		t.Helper()
		var order int64
		if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
			row, err := gitdb.New(u.Tx()).NextPushOrder(ctx, gitdb.NextPushOrderParams{OrgID: u.Organization(), ID: uuid.New()})
			if err != nil {
				return err
			}
			order = row.LastOrder
			// A push records its entries in the unit that numbers it.
			return h.recordTransport(ctx, u, uuid.New(), map[string]api.RefUpdate{"refs/heads/a": upd(ids)})
		}); err != nil {
			t.Fatal(err)
		}
		return order
	}
	for want := int64(1); want <= 3; want++ {
		if got := next(t); got != want {
			t.Fatalf("the push number %d, want %d", got, want)
		}
	}
	const racers = 8
	seen := make(chan int64, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seen <- next(t)
		}()
	}
	wg.Wait()
	close(seen)
	got := map[int64]bool{}
	for n := range seen {
		if n < 4 || n > 3+racers || got[n] {
			t.Errorf("the number %d is out of range or taken twice", n)
		}
		got[n] = true
	}
}
