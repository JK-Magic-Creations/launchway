package blob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The jobs that react to one event (expire a session, remove an object, fold) can be lost or can fail for a long time; none of
// them gives up (the queue retries them without limit), and the sweep is the second line: once in SweepInterval, for each
// Organization that has done anything, it looks at what is overdue, by the indexes of the tables and a batch at a time, and does
// what the event jobs would have done:
//
//   - sessions whose time is up (open ones are abandoned, a closing one is finished, a committed or closed one is purged), which
//     also gives back the reservations a lost job would have left held;
//   - objects tombstoned longer ago than the grace (their bytes are removed);
//   - candidates for collection that are due;
//   - growing objects: abandoned when nobody wrote for GrowConfig.IdleAfter, made ordinary objects when committed and their job was
//     lost, and their parts removed once they may go;
//   - the fold of the quota changes.
//
// It enqueues itself again for the next interval, so it keeps running for as long as the Organization has rows to look after.

// sweepBatch is how many sessions and how many tombstones one run of the sweep works through; what is left waits for the next run,
// which is enqueued at once when a batch was full.
const sweepBatch = 100

// scheduleSweep makes sure a sweep will run in an interval from now, once however often it is asked.
func (s *Service) scheduleSweep(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	return s.enqueue(ctx, tx, scope, jobSweep, foldPayload{}, dedup("blob.sweep"), jobRunAt(s.now().Add(s.cfg.SweepInterval)))
}

// sweep is the job.
func (s *Service) sweep(ctx context.Context, scope tenancy.Scope) error {
	var sessions []blobdb.NextSessionsRow
	var tombstones []blobdb.NextTombstonesRow
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		var err error
		if sessions, err = q.NextSessions(ctx, blobdb.NextSessionsParams{OrgID: org, Until: s.now(), Batch: sweepBatch}); err != nil {
			return err
		}
		due := s.now()
		tombstones, err = q.NextTombstones(ctx, blobdb.NextTombstonesParams{OrgID: org, Due: &due, Batch: sweepBatch})
		return err
	})
	if err != nil {
		return err
	}
	// One that cannot be ended or removed does not stop the rest: the errors are collected, and the job fails with them at its end.
	failed := s.endDue(ctx, scope, sessions, tombstones)
	retried := failed != nil
	if err = s.collect(ctx, scope); err != nil {
		return err
	}
	more, err := s.rounds(ctx, scope)
	if err != nil {
		return err
	}
	if err = s.fold(ctx, scope); err != nil {
		return err
	}
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if eerr := s.enqueue(ctx, tx, scope, jobReconcile, reconcilePayload{}, dedup("blob.reconcile"), jobRunAt(s.now().Add(s.cfg.ReconcileInterval))); eerr != nil {
			return eerr
		}
		// A sweep that could not do all of its work is tried again as the job it is: queueing another beside it would add a job
		// at every failure.
		switch {
		case retried:
			return nil
		case len(sessions) == sweepBatch || len(tombstones) == sweepBatch || more:
			return s.enqueue(ctx, tx, scope, jobSweep, foldPayload{}, dedup("blob.sweep"))
		}
		return s.scheduleSweep(ctx, tx, scope)
	})
	return errors.Join(failed, err)
}

// endDue ends the sessions whose time is up and removes the tombstones that are due.
func (s *Service) endDue(ctx context.Context, scope tenancy.Scope, sessions []blobdb.NextSessionsRow, tombstones []blobdb.NextTombstonesRow) error {
	var failed []error
	for _, row := range sessions {
		if err := s.endSessionByID(ctx, scope, row.ID, reasonExpired); err != nil {
			failed = append(failed, fmt.Errorf("ending the session %s: %w", row.ID, err))
		}
	}
	for _, t := range tombstones {
		if err := s.remove(ctx, scope, t.ID); err != nil {
			failed = append(failed, fmt.Errorf("removing the object %s: %w", t.ID, err))
		}
	}
	return errors.Join(failed...)
}

// recheckPayload names what an ended upload may have left at a store.
type recheckPayload struct {
	Store string `json:"store"`
	Key   string `json:"key"`
	Token string `json:"token"`
}

// scheduleRecheck makes a second cleanup of an ended upload for after the last URL issued for it has expired: a part sent
// through a URL while the upload was being aborted can leave bytes that the first abort did not see.
func (s *Service) scheduleRecheck(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row blobdb.KernelBlobSession) error {
	if row.UploadToken == nil {
		return nil
	}
	return s.enqueue(ctx, tx, scope, jobRecheck, recheckPayload{Store: row.Store, Key: row.StoreKey, Token: *row.UploadToken},
		jobRunAt(s.now().Add(MaxGrantTTL+time.Minute)), dedup("blob.recheck:"+row.StoreKey))
}

// recheck aborts the upload again and deletes the key, which no session, object or URL can use any more.
func (s *Service) recheck(ctx context.Context, scope tenancy.Scope, payload []byte) error {
	var p recheckPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return fmt.Errorf("%w: reading the payload: %w", ErrInvalid, err)
	}
	// The key must be one this part made for the Organization the job runs for, and no object may own it: a payload that names
	// another Organization's key, or the key of a committed object, deletes nothing.
	org := scope.Organization().ID()
	id, ok := idOfKey(org, p.Key)
	if !ok {
		return fmt.Errorf("%w: the key is not one of this Organization's", ErrInvalid)
	}
	// The object of the id owns the key only when it names it: another session's bytes under the same id are not the object's.
	owned := false
	if err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		o, gerr := q.GetObject(ctx, blobdb.GetObjectParams{OrgID: org, ID: id})
		owned = gerr == nil && o.StoreKey == p.Key
		if tenancy.IsNoRows(gerr) {
			return nil
		}
		return gerr
	}); err != nil {
		return err
	}
	if owned {
		return nil
	}
	spec, ok := s.cfg.Stores.get(p.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, p.Store)
	}
	if err := s.abortUpload(ctx, spec, p.Key, p.Token); err != nil {
		return fmt.Errorf("aborting the upload at the store: %w", err)
	}
	if err := storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, p.Key) }); err != nil {
		return err
	}
	// Compared with the store's own listing: an upload the store still lists parts for was not aborted (a part landed while the
	// abort ran). It is aborted again, and the job fails so that it is run once more and looks again.
	parts, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) ([]store.Part, error) { return spec.Store.ListParts(ctx, p.Key, p.Token) })
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrOtherKey):
		return nil
	case err != nil:
		return fmt.Errorf("listing the parts of the aborted upload: %w", err)
	case len(parts) == 0:
		return nil
	}
	if aerr := storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.AbortUpload(ctx, p.Key, p.Token) }); aerr != nil {
		return fmt.Errorf("aborting the upload again: %w", aerr)
	}
	return fmt.Errorf("%w: the store still listed %d parts of an aborted upload", ErrIncomplete, len(parts))
}

// rounds runs the rounds of the sweep that work through a page at a time: the lifecycle of objects, then growing objects. more says
// a page was full.
func (s *Service) rounds(ctx context.Context, scope tenancy.Scope) (bool, error) {
	more, err := s.lifecycleRound(ctx, scope)
	if err != nil {
		return false, err
	}
	moreGrowing, err := s.growSweep(ctx, scope)
	return more || moreGrowing, err
}
