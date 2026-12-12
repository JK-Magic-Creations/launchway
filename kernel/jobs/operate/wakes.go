package operate

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// staleWakes is how many polls a wake may wait unapplied before any server takes it, whichever part of the round its Organization is
// in. The server whose part it is applies it within one poll; when that server is busy with its own wakes, gone, or not yet known to
// be gone (a change in the number of servers moves the parts until the servers have seen it), every other server applies it once it
// is this old: the oldest wake waiting anywhere is always one any server may take.
const staleWakes = 4

// wakeWorkers is how many tasks of one server apply wakes: one cannot keep up with the wakes of ten thousand Organizations changing at
// once. They read from the same places, and an Organization one is applying is skipped by the others.
const wakeWorkers = 4

// staleRows is how many Organizations one walk of the old wakes looks at (the statement's own limit); every staleRestart-th sweep walks
// from the start instead of from where the last stopped. An old wake of one of the first staleRows Organizations that have wakes is
// therefore reached within staleRestart sweeps, whatever flow of wakes there is ahead of it; one of the others waits for the walk to
// come to it, at most (the Organizations that have any wakes) / staleRows sweeps.
const (
	staleRows    = 256
	staleRestart = 4
)

// wakeBackoff is how long the task that applies wakes waits after a pass that found some, when it is shorter than a poll.
const wakeBackoff = 10 * time.Millisecond

// wakes applies the wakes of the Organizations of this server's part, and the oldest of all, for as long as the server lives. It is a
// task of its own that never runs a handler, so a server whose workers are all in long jobs still applies them.
func (r *Running) wakes(ctx context.Context) error {
	q := r.q
	for ctx.Err() == nil {
		n, err := q.sweepWakes(ctx)
		if err != nil && ctx.Err() == nil {
			q.obs.Error("wake", err)
		}
		d := q.cfg.Poll
		if n > 0 {
			d = min(d, wakeBackoff)
		}
		if !q.pause(ctx, "the next look at the wakes", d) {
			break
		}
	}
	return nil
}

// sweepWakes reads the next wakes of this server's buckets and the oldest unapplied ones of any, and applies them. It says how many
// Organizations it looked at.
func (q *Queue) sweepWakes(ctx context.Context) (int, error) {
	q.cursorMu.Lock()
	buckets, cursors, staleAfter := q.share.buckets(), q.wakeAfter, q.staleAfter
	q.sweeps++
	restart := q.sweeps%staleRestart == 0
	if restart {
		staleAfter = uuid.Nil
	}
	q.cursorMu.Unlock()
	var own []uuid.UUID
	var stale []claimdb.StaleWokenRow
	err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		cq := claimdb.New(tx)
		own, _, err = cursors.take(ctx, buckets, wakeRows, wakeBatch, func(ctx context.Context, bucket int32, after uuid.UUID) ([]uuid.UUID, error) {
			return cq.ListWoken(ctx, claimdb.ListWokenParams{Bucket: bucket, After: after})
		})
		if err != nil {
			return err
		}
		stale, err = cq.StaleWoken(ctx, claimdb.StaleWokenParams{Now: q.now(), OlderMs: (staleWakes * q.cfg.Poll).Milliseconds(), After: staleAfter})
		return err
	})
	if err != nil {
		return 0, err
	}
	q.cursorMu.Lock()
	q.wakeAfter = cursors
	if !restart {
		if len(stale) < staleRows {
			q.staleAfter = uuid.Nil
		} else {
			q.staleAfter = stale[len(stale)-1].OrganizationID
		}
	}
	q.cursorMu.Unlock()
	orgs := own
	for _, row := range stale {
		if row.IsStale && !slices.Contains(orgs, row.OrganizationID) {
			orgs = append(orgs, row.OrganizationID)
		}
	}
	return len(orgs), q.applyWakes(ctx, orgs)
}
