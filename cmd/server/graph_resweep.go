package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The look at every Organization after a change of build: an Organization that nobody changes is filled into the software graph, and
// what an older build changed while it served (a rollout, a rollback) is found. It is a singleton of the cell, so one server of
// however many walks the Organizations, one short transaction each and one at a time (one connection of its pool), resting as long
// as a page took before the next. Where it has come to is kept in the database: a server that takes over goes on from there.
//
// A change of build is a look made by another build than the one recorded, or by the recorded one after no server of it was there
// for a while (resweepGap: a rollback to a build that does not look, then forward again). It starts once the settle delay has
// passed, which lets the older servers of a rollout finish. An Organization that fails leaves the look not done, and it is made
// again from the start an hour later. A look writes, so one that is suspended is not looked at: it is recorded as owed the look, and looked at within
// a beat or so of being resumed.
const (
	resweepName = "projects.graph_resweep"
	// resweepPage is how many Organizations are looked at between two records of where the look has come to.
	resweepPage = 100
	// resweepBeat is how often a server with nothing to do records that the build is there, and resweepGap how long without that
	// record means it was not.
	resweepBeat = 30 * time.Second
	resweepGap  = 3 * time.Minute
	// resweepAgain is how long after a look with a failure the next begins.
	resweepAgain = time.Hour
)

// resweeper is this server's part in the look.
type resweeper struct {
	cell   *admin.Cell
	places *projects.Service
	clock  clock.Clock
	settle time.Duration
	build  string
	// look is what is done for each Organization, in a transaction of it; fenced refuses a server that no longer holds the lease.
	look   func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error
	fenced func(ctx context.Context, lease operate.Lease, tx tenancy.Tx) error
	// fill fills one batch of what an older build wrote without, after look, each batch in a transaction of its own and from
	// where the one before ended; none left is 0.
	fill func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after graph.FillPosition) (int, graph.FillPosition, error)

	mu   sync.Mutex
	next time.Time
	// owedAt is when the Organizations still owed a look are next tried, and owedAfter the last of those tried.
	owedAt    time.Time
	owedAfter uuid.UUID
}

func newResweeper(cell *admin.Cell, places *projects.Service, clk clock.Clock, settle time.Duration, build string) *resweeper {
	return &resweeper{cell: cell, places: places, clock: clk, settle: settle, build: build, look: places.Resweep,
		fill: func(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, after graph.FillPosition) (int, graph.FillPosition, error) {
			return 0, after, nil
		},
		fenced: func(ctx context.Context, lease operate.Lease, tx tenancy.Tx) error { return lease.Fenced(ctx, tx) }}
}

// buildOfThisProgram is a digest of the program file of this server: two builds differ in it.
func buildOfThisProgram() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	if err = errors.Join(err, f.Close()); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// run looks at the next page of Organizations when there is one to look at.
func (r *resweeper) run(ctx context.Context, lease operate.Lease) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	lease.Progress()
	now := r.clock.Now().Truncate(time.Microsecond) // as the database keeps a time, so a time read back is the same
	owed := r.payOwed(ctx, lease, now)
	if now.Before(r.next) {
		return owed
	}
	sw, err := r.record(ctx, lease, func(sw projects.Sweep, found bool) projects.Sweep { return r.current(sw, found, now) })
	if err != nil {
		return err
	}
	if sw.Done || now.Before(sw.BeganAt.Add(r.settle)) {
		r.next = now.Add(min(resweepBeat, max(r.settle, time.Second)))
		return owed
	}
	page, err := r.cell.Walk(ctx, sw.After, resweepPage)
	if err != nil {
		return fmt.Errorf("list the Organizations: %w", err)
	}
	failed, stopped := r.page(ctx, lease, page.Items)
	if stopped != nil {
		return stopped
	}
	done := r.clock.Now()
	_, err = r.record(ctx, lease, func(cur projects.Sweep, _ bool) projects.Sweep {
		if cur.Build != sw.Build || !cur.BeganAt.Equal(sw.BeganAt) {
			return cur // another look was begun meanwhile
		}
		return r.moved(cur, page.Next, failed != nil, done)
	})
	r.next = done.Add(done.Sub(now)) // it rests as long as it worked
	return errors.Join(owed, failed, err)
}

// current is the look as this server finds it: the recorded one, or a new one after a change of build.
func (r *resweeper) current(sw projects.Sweep, found bool, now time.Time) projects.Sweep {
	if !found || sw.Build != r.build || now.Sub(sw.SeenAt) > resweepGap {
		sw = projects.Sweep{Build: r.build, BeganAt: now}
	}
	sw.SeenAt = now
	return sw
}

// moved is the look after a page: at the next one, done, or to be made again because an Organization failed.
func (r *resweeper) moved(sw projects.Sweep, next uuid.UUID, failed bool, now time.Time) projects.Sweep {
	sw.After, sw.Failed, sw.SeenAt = next, sw.Failed || failed, now
	switch {
	case next != uuid.Nil:
	case sw.Failed:
		sw.Failed, sw.BeganAt = false, now.Add(resweepAgain-r.settle)
	default:
		sw.Done = true
	}
	return sw
}

// page looks at each Organization of a page, one transaction each. An Organization that fails does not hold back the others: the
// failures are answered in failed; stopped is the end of the server's run.
func (r *resweeper) page(ctx context.Context, lease operate.Lease, orgs []tenancy.Organization) (failed, stopped error) {
	for _, o := range orgs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var err error
		if o.State() == tenancy.Suspended { // a look writes, and nothing is written to a suspended Organization
			err = admin.Housekeep(ctx, r.cell, func(ctx context.Context, tx tenancy.Tx) error {
				return r.places.Owe(ctx, tx, resweepName, o.ID(), r.build, r.clock.Now())
			})
		} else {
			err = r.one(ctx, lease, admin.OrgScope(o))
		}
		// One being deleted has nothing to fill.
		if err != nil && !errors.Is(err, tenancy.ErrGone) && !errors.Is(err, tenancy.ErrNotFound) {
			failed = errors.Join(failed, fmt.Errorf("organization %s: %w", o.ID(), err))
		}
		lease.Progress()
	}
	return failed, nil
}

// one looks at an Organization and then fills what an older build left out, batch after batch.
func (r *resweeper) one(ctx context.Context, lease operate.Lease, scope tenancy.Scope) error {
	err := admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return r.look(ctx, tx, scope) })
	if err != nil {
		return err
	}
	return r.fillAll(ctx, lease, scope)
}

// fillAll passes over what an older build left out, a batch a transaction, until a whole pass from the front finds nothing: a
// server of that build may write behind the pass while it goes. A long fill says once a beat that the build is still there:
// without it, the record would be older than resweepGap and the next server to read it would begin the look again.
func (r *resweeper) fillAll(ctx context.Context, lease operate.Lease, scope tenancy.Scope) error {
	var after graph.FillPosition
	beat, inPass := r.clock.Now(), 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		lease.Progress()
		filled := 0
		if err := admin.Operate(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (ferr error) {
			filled, after, ferr = r.fill(ctx, tx, scope, after)
			return ferr
		}); err != nil {
			return err
		}
		if now := r.clock.Now().Truncate(time.Microsecond); now.Sub(beat) >= resweepBeat {
			beat = now
			if err := r.stillThere(ctx, lease, now); err != nil {
				return err
			}
		}
		if inPass += filled; filled > 0 {
			continue
		}
		if inPass == 0 {
			return nil
		}
		after, inPass = graph.FillPosition{}, 0
	}
}

// stillThere records that this build is there, unless the record is already older than resweepGap: then no server of it was there
// for that long, and the look is to be begun again, which a record made now would hide.
func (r *resweeper) stillThere(ctx context.Context, lease operate.Lease, now time.Time) error {
	_, err := r.record(ctx, lease, func(sw projects.Sweep, _ bool) projects.Sweep {
		if sw.Build == r.build && now.Sub(sw.SeenAt) <= resweepGap {
			sw.SeenAt = now
		}
		return sw
	})
	return err
}

// payOwed tries, once a beat, the next page of the Organizations still owed a look. Nothing tells it of a resume: a resumed
// Organization is looked at when its page comes round, within a beat while no more than a page of them are owed, and within as
// many beats as there are pages otherwise.
func (r *resweeper) payOwed(ctx context.Context, lease operate.Lease, now time.Time) (failed error) {
	if now.Before(r.owedAt) {
		return nil
	}
	r.owedAt = now.Add(resweepBeat)
	var owed []uuid.UUID
	err := admin.Housekeep(ctx, r.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		owed, err = r.places.Owed(ctx, tx, resweepName, r.owedAfter, resweepPage)
		return err
	})
	if err != nil {
		return fmt.Errorf("list the Organizations still to look at: %w", err)
	}
	r.owedAfter = uuid.Nil // the next beat starts over, unless there are more than a page
	if len(owed) == resweepPage {
		r.owedAfter = owed[len(owed)-1]
	}
	for _, id := range owed {
		if err := r.pay(ctx, lease, id); err != nil {
			failed = errors.Join(failed, fmt.Errorf("organization %s: %w", id, err))
		}
		lease.Progress()
	}
	return failed
}

// pay makes the look an Organization is owed, unless it is still suspended, and removes the record once it is made or there is
// nothing left to look at.
func (r *resweeper) pay(ctx context.Context, lease operate.Lease, id uuid.UUID) error {
	o, err := r.cell.GetByID(ctx, id)
	if err == nil {
		if o.State() == tenancy.Suspended {
			return nil
		}
		err = r.one(ctx, lease, admin.OrgScope(o))
	}
	if err != nil && !errors.Is(err, tenancy.ErrGone) && !errors.Is(err, tenancy.ErrNotFound) {
		return err
	}
	return admin.Housekeep(ctx, r.cell, func(ctx context.Context, tx tenancy.Tx) error {
		if ferr := r.fenced(ctx, lease, tx); ferr != nil {
			return ferr
		}
		return r.places.Paid(ctx, tx, resweepName, id)
	})
}

// record changes the record of the look under its lock, for the server that holds the lease, and answers it as written.
func (r *resweeper) record(ctx context.Context, lease operate.Lease, change func(projects.Sweep, bool) projects.Sweep) (out projects.Sweep, err error) {
	err = admin.Housekeep(ctx, r.cell, func(ctx context.Context, tx tenancy.Tx) error {
		if ferr := r.fenced(ctx, lease, tx); ferr != nil {
			return ferr
		}
		sw, found, lerr := r.places.LockSweep(ctx, tx, resweepName)
		if lerr != nil {
			return lerr
		}
		out = change(sw, found)
		return r.places.SaveSweep(ctx, tx, resweepName, out)
	})
	return out, err
}
