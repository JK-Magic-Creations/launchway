package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The look at every Organization after a start: an Organization that nobody changes is filled into the software graph, and what an
// older build changed while it served (a rollout, a rollback) is found. A server walks the Organizations of its cell once after it
// has started, a page at a time, after the settle delay that lets the older builds finish; each Organization is one short
// transaction of its own that reads, and writes only when there is something to do. A walk cut off by a restart is made again from
// the start by the next one, which changes nothing that was already done.
const (
	resweepName = "projects.graph_resweep"
	// resweepPage is how many Organizations one page of the walk holds, resweepPages how many pages one run of the job walks.
	resweepPage  = 100
	resweepPages = 10
)

// resweeper is the walk of one server: where it has come to.
type resweeper struct {
	cell   *admin.Cell
	places *projects.Service
	clock  clock.Clock
	settle time.Duration

	mu      sync.Mutex
	started time.Time
	after   uuid.UUID
	done    bool
}

func newResweeper(cell *admin.Cell, places *projects.Service, clk clock.Clock, settle time.Duration) *resweeper {
	return &resweeper{cell: cell, places: places, clock: clk, settle: settle, started: clk.Now()}
}

// run walks the next pages of Organizations. An Organization that cannot be looked at does not hold back the others: its failure is
// answered at the end of the run, and a server that starts later looks again.
func (r *resweeper) run(ctx context.Context, _ operate.Lease) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.done || r.clock.Since(r.started) < r.settle {
		return nil
	}
	var failed error
	for range resweepPages {
		page, err := r.cell.Walk(ctx, r.after, resweepPage)
		if err != nil {
			return errors.Join(failed, fmt.Errorf("list the Organizations: %w", err))
		}
		for _, o := range page.Items {
			scope := admin.OrgScope(o)
			err = admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				return r.places.Resweep(ctx, tx, scope)
			})
			// One being deleted has nothing to fill, and one that is suspended takes no change: a later start looks again.
			if err != nil && !errors.Is(err, tenancy.ErrGone) && !errors.Is(err, tenancy.ErrNotFound) && !errors.Is(err, tenancy.ErrSuspended) {
				failed = errors.Join(failed, fmt.Errorf("organization %s: %w", o.ID(), err))
			}
		}
		if err = ctx.Err(); err != nil {
			return errors.Join(failed, err)
		}
		if page.Next == uuid.Nil {
			r.done = true
			return failed
		}
		r.after = page.Next
	}
	return failed
}
