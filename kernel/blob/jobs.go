package blob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// errNotYet is returned by a job that ran before its time (a clock that is a little behind): the queue tries it again.
var errNotYet = errors.New("blob: the job ran before its time")

// collectBatch is how many candidates one transaction of the collection job looks at.
const collectBatch = 100

// Register adds the part's jobs to the registry of the program's job server: fold (applies quota changes), expire (ends an upload
// session nobody committed, or cleans a finished one), collect (deletes objects nothing refers to any more) and remove (removes
// the bytes of a tombstoned object). Each is event-driven: it is enqueued, for one Organization, by the change that needs it.
func (s *Service) Register(reg *jobs.Registry) error {
	for _, k := range []struct {
		kind string
		h    jobs.LongHandler
		wait time.Duration
	}{
		{jobFold, s.runFold, 5 * time.Minute},
		{jobExpire, s.runExpire, 10 * time.Minute},
		{jobCollect, s.runCollect, 5 * time.Minute},
		{jobRemove, s.runRemove, 10 * time.Minute},
		{jobSweep, s.runSweep, 10 * time.Minute},
		{jobRecheck, s.runRecheck, 5 * time.Minute},
		{jobReconcile, s.runReconcile, 10 * time.Minute},
		{jobVerify, s.runVerify, 30 * time.Minute},
		{jobRelease, s.runRelease, 30 * time.Minute},
		{jobCompose, s.runCompose, s.cfg.Grow.ComposeTimeout},
		{jobRemoveGrowing, s.runRemoveGrowing, s.cfg.Grow.RemoveTimeout},
	} {
		if err := reg.RegisterLong(part, k.kind, k.h, jobs.KindOptions{Timeout: k.wait}); err != nil {
			return fmt.Errorf("registering %s: %w", k.kind, err)
		}
	}
	return nil
}

func (s *Service) runFold(ctx context.Context, ref work.Ref, _ []byte) (jobs.Record, error) {
	return nil, s.fold(ctx, work.RefScope(ref))
}

func (s *Service) runCompose(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var p idPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("reading the payload: %w", err)
	}
	return nil, s.composeOrQuarantine(ctx, work.RefScope(ref), p.ID)
}

func (s *Service) runRemoveGrowing(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var p idPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("reading the payload: %w", err)
	}
	return nil, s.removeGrowing(ctx, work.RefScope(ref), p.ID)
}

func (s *Service) runExpire(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var p idPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("reading the payload: %w", err)
	}
	return nil, s.expire(ctx, work.RefScope(ref), p.ID)
}

func (s *Service) runCollect(ctx context.Context, ref work.Ref, _ []byte) (jobs.Record, error) {
	return nil, s.collect(ctx, work.RefScope(ref))
}

func (s *Service) runSweep(ctx context.Context, ref work.Ref, _ []byte) (jobs.Record, error) {
	return nil, s.sweep(ctx, work.RefScope(ref))
}

func (s *Service) runReconcile(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	return nil, s.reconcile(ctx, work.RefScope(ref), payload)
}

func (s *Service) runVerify(ctx context.Context, ref work.Ref, _ []byte) (jobs.Record, error) {
	return nil, s.verifyJob(ctx, work.RefScope(ref))
}

func (s *Service) runRelease(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var p idPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("reading the payload: %w", err)
	}
	return nil, s.releaseQuarantine(ctx, work.RefScope(ref), p.ID)
}

func (s *Service) runRecheck(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	return nil, s.recheck(ctx, work.RefScope(ref), payload)
}

func (s *Service) runRemove(ctx context.Context, ref work.Ref, payload []byte) (jobs.Record, error) {
	var p idPayload
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, fmt.Errorf("reading the payload: %w", err)
	}
	return nil, s.remove(ctx, work.RefScope(ref), p.ID)
}

// expire ends the life of a session whose time is up. An open session is abandoned (see closeSession); one a crash left closing is
// finished; a committed or closed one is only cleaned of its rows. It is safe to run twice and from two servers.
func (s *Service) expire(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	var row blobdb.KernelBlobSession
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: scope.Organization().ID(), ID: id})
		row = r
		return err
	})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if row.ExpiresAt.After(s.now()) {
		return fmt.Errorf("%w: the session ends at %s", errNotYet, row.ExpiresAt.UTC().Format(time.RFC3339))
	}
	return s.endSession(ctx, scope, row, reasonExpired)
}

// endSessionByID loads a session and ends it; a session that is gone is ended.
func (s *Service) endSessionByID(ctx context.Context, scope tenancy.Scope, id uuid.UUID, reason string) error {
	var row blobdb.KernelBlobSession
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, gerr := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: scope.Organization().ID(), ID: id})
		row = r
		return gerr
	})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.endSession(ctx, scope, row, reason)
}

// purgeSession deletes the rows of a session that has ended.
func (s *Service) purgeSession(ctx context.Context, scope tenancy.Scope, sess blobdb.KernelBlobSession) error {
	id := sess.ID
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		if _, err := q.DeleteSessionParts(ctx, blobdb.DeleteSessionPartsParams{OrgID: org, SessionID: id, StoreKey: sess.StoreKey}); err != nil {
			return err
		}
		n, err := q.DeleteSession(ctx, blobdb.DeleteSessionParams{OrgID: org, ID: id, StoreKey: sess.StoreKey})
		if err != nil || n == 0 {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindSessionPurged, object: id})
	})
}

// busyRetry is how long a candidate that another request holds waits before it is looked at again.
const busyRetry = time.Minute

// collect takes the candidates that are due, a batch at a time, and tombstones the objects that nothing holds, refers to or
// retains. A candidate that is still held or referenced is dropped (whoever lets go of it adds it again); one that is retained
// comes back when the retention ends.
func (s *Service) collect(ctx context.Context, scope tenancy.Scope) error {
	if suspended, err := s.suspended(ctx, scope); err != nil || suspended {
		return err // a suspended Organization is not changed; the candidates wait
	}
	for {
		n, err := s.collectBatchOnce(ctx, scope)
		if err != nil {
			return err
		}
		if n < collectBatch {
			return nil
		}
	}
}

func (s *Service) collectBatchOnce(ctx context.Context, scope tenancy.Scope) (int, error) {
	n := 0
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		ids, err := q.TakeCandidates(ctx, blobdb.TakeCandidatesParams{OrgID: scope.Organization().ID(), Now: s.now(), Batch: collectBatch})
		if err != nil {
			return err
		}
		n = len(ids)
		for _, id := range ids {
			if err = s.collectOne(ctx, q, tx, scope, id); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

func (s *Service) collectOne(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	org := scope.Organization().ID()
	l, err := lockObject(ctx, q, org, id)
	switch {
	case errors.Is(err, ErrNotFound) || err == nil && l.State != objLive:
		return nil
	case errors.Is(err, ErrBusy):
		return s.candidate(ctx, tx, scope, id, s.now().Add(busyRetry)) // another request has it: look again later
	case err != nil:
		return err
	}
	referenced, err := q.HasRef(ctx, blobdb.HasRefParams{OrgID: org, ObjectID: id})
	if err != nil || referenced {
		return err
	}
	switch err = s.deletable(ctx, q, org, id, l.RetentionEndsAt, l.QuarantinedAt); {
	case err == nil:
		if terr := s.tombstone(ctx, q, tx, scope, id, l.KindName, l.SourceObjectID); !errors.Is(terr, ErrIsSource) {
			return terr
		}
		return nil // cache objects are made from it: their removal makes it a candidate again
	case errors.Is(err, ErrHeld), errors.Is(err, ErrQuarantined):
		return nil
	case errors.Is(err, ErrRetained):
		return s.candidate(ctx, tx, scope, id, *l.RetentionEndsAt)
	default:
		return err
	}
}

// remove removes the bytes of a tombstoned object and then its rows. The state goes from tombstoned to removing first, so the
// work is claimed; a crash after it leaves a removing object that the next run of the job (it is retried) finishes. Deleting at
// the store is idempotent, so running twice does no harm.
func (s *Service) remove(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	if suspended, err := s.suspended(ctx, scope); err != nil || suspended {
		return err // a suspended Organization loses nothing; the sweep finds the object again when the suspension ends
	}
	claimed, found, err := s.claimRemoval(ctx, scope, id)
	if err != nil || !found {
		return err
	}
	spec, ok := s.cfg.Stores.get(claimed.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, claimed.Store)
	}
	if err = storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, claimed.StoreKey) }); err != nil {
		return fmt.Errorf("deleting the bytes of the object: %w", err)
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		if _, err = q.DeleteHoldsOfObject(ctx, blobdb.DeleteHoldsOfObjectParams{OrgID: org, ObjectID: id}); err != nil {
			return err
		}
		n, derr := q.DeleteObject(ctx, blobdb.DeleteObjectParams{OrgID: org, ID: id})
		if derr != nil || n == 0 {
			return derr
		}
		if err = s.returnRemoved(ctx, q, scope, claimed.Size); err != nil {
			return err
		}
		if err = s.scheduleFold(ctx, tx, scope); err != nil {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindObjectRemoved, object: id, store: claimed.Store, size: claimed.Size})
	})
}

// claimRemoval takes a tombstoned object whose grace is over to removing. found is false when there is nothing to remove (the
// object is gone, or was brought back); a grace that is not over yet is errNotYet.
func (s *Service) claimRemoval(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (claimed blobdb.ClaimRemovalRow, found bool, err error) {
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		due := s.now()
		r, cerr := q.ClaimRemoval(ctx, blobdb.ClaimRemovalParams{OrgID: org, ID: id, Due: &due})
		if cerr == nil {
			claimed, found = r, true
			return nil
		}
		if !tenancy.IsNoRows(cerr) {
			return cerr
		}
		o, gerr := q.GetObject(ctx, blobdb.GetObjectParams{OrgID: org, ID: id})
		if tenancy.IsNoRows(gerr) || (gerr == nil && o.State == objLive) {
			return nil
		}
		if gerr == nil {
			return fmt.Errorf("%w: the grace of the tombstone is not over", errNotYet)
		}
		return gerr
	})
	return claimed, found, err
}
