package blob

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	kernelwait "github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The quota of an Organization is a limit on bytes and on objects, kept so that no request waits for another and no number of
// requests at once can pass the limit. docs/internals/blob/index.md has the argument; in short:
//
//   - What the Organization may still take is split over SliceCount rows (the slices). A request takes what it needs from the
//     slices it can lock without waiting (SKIP LOCKED), in one statement, all or nothing, and records where it took from on its
//     session. Taking is the only thing that writes a slice on the request path. No request waits for a lock: one that finds
//     every slice locked holds no slice, looks again a few times after a short pause (508 ms in all at the longest), and then
//     says ErrBusy.
//   - Every other movement (a commit settling its reservation, an abandoned upload giving it back, a removed object giving its
//     size back) only inserts a row of changes. The fold, a job, adds the rows up and applies them: the credits to a slice, the
//     rest to the one row of totals, which only the fold writes.
//   - Free + held + used is the limit at every moment of every transaction (a reservation moves bytes from free to held in
//     the transaction that inserts the session; a commit moves held to used by a change row). The fold also notices when
//     the limit itself changed (the sum no longer adds up) and adds or takes the difference.

// The waits of a reservation that finds every slice held: the first, doubled each time until the last, each spread between itself
// and twice itself. A request waits 508 ms in all at the longest before it is told ErrBusy.
const (
	firstSliceWait = 2 * time.Millisecond
	lastSliceWait  = 128 * time.Millisecond
)

// reservation is what a request took: the slices, and from each how many bytes and objects.
type reservation struct {
	slices  []int16
	bytes   []int64
	objects []int64
}

// ensureQuota makes the slices and the totals of the Organization the first time it takes any. The totals are inserted first: of
// two requests that do it at the same time, the second waits at the unique key of the totals for the first to end (once in the
// life of an Organization, and for no longer than the lock timeout of the connection), then inserts nothing and records nothing.
func (s *Service) ensureQuota(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope) error {
	org := scope.Organization().ID()
	n, err := q.QuotaIsSet(ctx, org)
	if err != nil || n >= SliceCount {
		return err
	}
	id, err := newID()
	if err != nil {
		return err
	}
	made, err := q.InsertTotals(ctx, blobdb.InsertTotalsParams{OrgID: org, ID: id})
	if err != nil {
		return err
	}
	limit, err := tenancy.Limit(ctx, tx, scope, tenancy.LimitStorageBytes)
	if err != nil {
		return fmt.Errorf("reading the storage limit: %w", err)
	}
	for i := range int64(SliceCount) {
		sid, ierr := newID()
		if ierr != nil {
			return ierr
		}
		bytes, objects := limit/SliceCount, s.cfg.MaxObjectsPerOrg/SliceCount
		if i == 0 {
			bytes, objects = limit-bytes*(SliceCount-1), s.cfg.MaxObjectsPerOrg-objects*(SliceCount-1)
		}
		if ierr = q.InsertSlice(ctx, blobdb.InsertSliceParams{OrgID: org, ID: sid, Slice: int16(i), FreeBytes: bytes, FreeObjects: objects}); ierr != nil {
			return ierr
		}
	}
	if made == 0 {
		return nil
	}
	return s.record(ctx, tx, scope, event{kind: KindQuotaCreated, size: limit})
}

// reserve takes room for one object of the given stored size. The usual request locks one slice only (the first, from a starting
// point of its own, that nobody holds and that has the room), so requests of one Organization run side by side. When no single
// slice can give all of it, the request looks at every slice it can lock and takes from several, all or nothing.
//
// It returns ErrQuotaExceeded when the limit leaves no room (whatever the slices hold, and what is waiting to be folded, cannot
// make it fit) and ErrBusy when it could not look at every slice, or when credits that have not been folded yet would make it
// fit; in both nothing was taken. A reservation can never take more than the slices hold, and the slices hold only what is
// free, so the limit is never passed.
func (s *Service) reserve(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, id uuid.UUID, size int64) (reservation, error) {
	return s.reserveFor(ctx, q, scope, id, size, 1)
}

// reserveFor is reserve for a number of objects: one for an object that starts, none for a step of room a growing object adds.
func (s *Service) reserveFor(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, id uuid.UUID, size, objects int64) (reservation, error) {
	org := scope.Organization().ID()
	for wait := firstSliceWait; ; wait *= 2 {
		one, err := q.ReserveOneSlice(ctx, blobdb.ReserveOneSliceParams{OrgID: org, Bytes: size, Objects: objects, Start: int32(id[15]) % SliceCount})
		if err != nil {
			return reservation{}, err
		}
		if len(one) == 1 {
			return reservation{slices: []int16{one[0]}, bytes: []int64{size}, objects: []int64{objects}}, nil
		}
		rows, err := q.ReserveQuota(ctx, blobdb.ReserveQuotaParams{OrgID: org, Bytes: size, Objects: objects})
		if err != nil {
			return reservation{}, err
		}
		if len(rows) == 0 {
			return reservation{}, fmt.Errorf("%w: the reservation statement returned nothing", errBadState)
		}
		// Every slice was held by another request, so this one holds no lock and may look again: a reservation is held for the
		// length of a short transaction, and clients that move many things at once are not to be refused for that.
		if !rows[0].Fits && rows[0].Seen == 0 && wait <= lastSliceWait {
			if err = kernelwait.For(ctx, "a quota slice held by another request", kernelwait.Jitter(2*wait)); err != nil {
				return reservation{}, err
			}
			continue
		}
		if !rows[0].Fits {
			return reservation{}, s.refusal(ctx, q, org, size, objects, int(rows[0].Seen))
		}
		var r reservation
		for _, row := range rows {
			if row.Slice < 0 {
				continue
			}
			r.slices, r.bytes, r.objects = append(r.slices, row.Slice), append(r.bytes, row.Bytes), append(r.objects, row.Objects)
		}
		return r, nil
	}
}

// refusal says why nothing was taken: busy when slices were held by others or when unfolded credits would make it fit, over the
// limit otherwise.
func (*Service) refusal(ctx context.Context, q *blobdb.Queries, org uuid.UUID, size, objects int64, seen int) error {
	if seen < SliceCount {
		return fmt.Errorf("%w: %d of %d quota slices were free to look at", ErrBusy, seen, SliceCount)
	}
	st, err := q.QuotaState(ctx, org)
	if err != nil {
		return err
	}
	pc, err := q.PendingChanges(ctx, org)
	if err != nil {
		return err
	}
	if st.FreeBytes+pc.FreeBytes >= size && st.FreeObjects+pc.FreeObjects >= objects {
		return fmt.Errorf("%w: room that was given back is not folded into the quota yet", ErrBusy)
	}
	return fmt.Errorf("%w: %d bytes and %d objects do not fit", ErrQuotaExceeded, size, objects)
}

// change inserts a row of changes.
func (s *Service) change(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, p blobdb.InsertChangeParams) error {
	id, err := newID()
	if err != nil {
		return err
	}
	p.OrgID, p.ID, p.Now = scope.Organization().ID(), id, s.now()
	return q.InsertChange(ctx, p)
}

// hold records that a reservation was made: the bytes moved from free to held (the slices already show the free side).
func (s *Service) hold(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, size int64) error {
	return s.change(ctx, q, scope, blobdb.InsertChangeParams{DHeldBytes: size, DHeldObjects: 1})
}

// holdBytes records that a growing object reserved room: bytes, and the object itself when it starts.
func (s *Service) holdBytes(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, size, objects int64) error {
	return s.change(ctx, q, scope, blobdb.InsertChangeParams{DHeldBytes: size, DHeldObjects: objects})
}

// settle records that a committed upload turns what it held into what the Organization uses.
func (s *Service) settle(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, size int64) error {
	return s.change(ctx, q, scope, blobdb.InsertChangeParams{DHeldBytes: -size, DHeldObjects: -1, DUsedBytes: size, DUsedObjects: 1})
}

// release gives a reservation back, to the slices it came from.
func (s *Service) release(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, r reservation) error {
	for i, sl := range r.slices {
		p := blobdb.InsertChangeParams{Slice: sl, DFreeBytes: r.bytes[i], DFreeObjects: r.objects[i], DHeldBytes: -r.bytes[i], DHeldObjects: -r.objects[i]}
		if err := s.change(ctx, q, scope, p); err != nil {
			return err
		}
	}
	return nil
}

// returnRemoved gives back what a removed object used.
func (s *Service) returnRemoved(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, size int64) error {
	return s.change(ctx, q, scope, blobdb.InsertChangeParams{DFreeBytes: size, DFreeObjects: 1, DUsedBytes: -size, DUsedObjects: -1})
}

// Usage is what the Organization uses, as the part can tell it cheaply: the totals as of the last fold plus the changes since.
type Usage struct {
	UsedBytes, UsedObjects int64
	// HeldBytes and HeldObjects are reserved by uploads in progress.
	HeldBytes, HeldObjects int64
	// FreeBytes and FreeObjects are what a new upload may still take.
	FreeBytes, FreeObjects int64
	// Unfolded is how many changes the numbers include that the fold has not applied yet.
	Unfolded int64
}

// Usage reads the usage of the Organization of the scope: three index-served reads, none of them a scan of the objects.
func (s *Service) Usage(ctx context.Context, scope tenancy.Scope) (Usage, error) {
	var u Usage
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		st, err := q.QuotaState(ctx, org)
		if err != nil {
			return err
		}
		pc, err := q.PendingChanges(ctx, org)
		if err != nil {
			return err
		}
		u = Usage{UsedBytes: st.UsedBytes + pc.UsedBytes, UsedObjects: st.UsedObjects + pc.UsedObjects, HeldBytes: st.HeldBytes + pc.HeldBytes,
			HeldObjects: st.HeldObjects + pc.HeldObjects, FreeBytes: st.FreeBytes + pc.FreeBytes, FreeObjects: st.FreeObjects + pc.FreeObjects, Unfolded: pc.Changes}
		return nil
	})
	return u, err
}

// foldBatch is how many changes one fold takes.
const foldBatch = 500

// foldPayload is the payload of the fold job: it has none that matters (the Organization is the scope of the job).
type foldPayload struct{}

// scheduleFold asks for a fold, once however many changes there are, and makes sure the sweep of the Organization is scheduled.
func (s *Service) scheduleFold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	if err := s.scheduleSweep(ctx, tx, scope); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, scope, jobFold, foldPayload{}, dedup("blob.fold"))
}

// fold applies the unfolded changes, a batch at a time, and then notices a change of the limit.
func (s *Service) fold(ctx context.Context, scope tenancy.Scope) error {
	for {
		more, err := s.foldBatchOnce(ctx, scope)
		if err != nil {
			return err
		}
		if !more {
			break
		}
	}
	return s.syncLimits(ctx, scope)
}

// foldBatchOnce takes one batch of changes and applies it, in one transaction: the changes are deleted by the statement that
// takes them, so a failure leaves them all for the next try.
func (s *Service) foldBatchOnce(ctx context.Context, scope tenancy.Scope) (bool, error) {
	more := false
	err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		rows, err := q.TakeChanges(ctx, blobdb.TakeChangesParams{OrgID: org, Batch: foldBatch})
		if err != nil || len(rows) == 0 {
			return err
		}
		more = len(rows) == foldBatch
		var free, freeObjects int64
		var t blobdb.ApplyTotalsParams
		for _, r := range rows {
			free, freeObjects = free+r.DFreeBytes, freeObjects+r.DFreeObjects
			t.DUsedBytes, t.DUsedObjects = t.DUsedBytes+r.DUsedBytes, t.DUsedObjects+r.DUsedObjects
			t.DHeldBytes, t.DHeldObjects = t.DHeldBytes+r.DHeldBytes, t.DHeldObjects+r.DHeldObjects
		}
		t.OrgID = org
		if aerr := q.ApplyTotals(ctx, t); aerr != nil {
			return aerr
		}
		if free == 0 && freeObjects == 0 {
			return nil
		}
		return s.credit(ctx, q, org, free, freeObjects)
	})
	return more, err
}

// syncLimits adds to the slices or takes from them what the limits changed by. It reads in a repeatable snapshot, so the sum it
// checks is one that was true at one moment, and writes only when the sum is not the limit. Runs for one Organization are
// serialised by a write to its totals row (see below), so a drift is credited once.
func (s *Service) syncLimits(ctx context.Context, scope tenancy.Scope) error {
	return tenancy.InOrg(ctx, scope, tenancy.Options{Isolation: tenancy.RepeatableRead, RerunUpTo: 5}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		org := scope.Organization().ID()
		// One sync of an Organization's limits at a time: this write conflicts with the same write of another run, which then fails
		// to serialise and runs again from the state the first left. Without it two runs see the same drift and credit it twice.
		if _, err := q.TouchTotalsForSync(ctx, blobdb.TouchTotalsForSyncParams{OrgID: org, Now: s.now()}); err != nil {
			return err
		}
		st, err := q.QuotaState(ctx, org)
		if err != nil {
			return err
		}
		pc, err := q.PendingChanges(ctx, org)
		if err != nil || pc.Changes >= 1000 {
			return err // a pile too long to sum: the next fold will have it shorter
		}
		limit, err := tenancy.Limit(ctx, tx, scope, tenancy.LimitStorageBytes)
		if err != nil {
			return err
		}
		bytes := limit - (st.FreeBytes + pc.FreeBytes + st.UsedBytes + pc.UsedBytes + st.HeldBytes + pc.HeldBytes)
		objects := s.cfg.MaxObjectsPerOrg - (st.FreeObjects + pc.FreeObjects + st.UsedObjects + pc.UsedObjects + st.HeldObjects + pc.HeldObjects)
		return s.applyDrift(ctx, q, org, bytes, objects)
	})
}

// credit adds room to a slice: one that no request holds, and when every one is held, a slice it waits for (a request holds a
// slice for the length of one statement, and the wait is bounded by the lock timeout of the connection), so the fold is never
// starved by a stream of reservations.
func (*Service) credit(ctx context.Context, q *blobdb.Queries, org uuid.UUID, bytes, objects int64) error {
	n, err := q.AddToSlice(ctx, blobdb.AddToSliceParams{OrgID: org, DFreeBytes: bytes, DFreeObjects: objects})
	if err != nil || n > 0 {
		return err
	}
	_, err = q.AddToSliceNumbered(ctx, blobdb.AddToSliceNumberedParams{OrgID: org, Slice: 0, DFreeBytes: bytes, DFreeObjects: objects})
	return err
}

func (s *Service) applyDrift(ctx context.Context, q *blobdb.Queries, org uuid.UUID, bytes, objects int64) error {
	switch {
	case bytes == 0 && objects == 0:
		return nil
	case bytes >= 0 && objects >= 0:
		return s.credit(ctx, q, org, bytes, objects)
	default:
		// One of them went down: take back what the slices have of it, and credit the other if it went up.
		took, err := q.DebitSlices(ctx, blobdb.DebitSlicesParams{OrgID: org, Bytes: max(-bytes, 0), Objects: max(-objects, 0)})
		if err != nil {
			return err
		}
		_ = took // what could not be taken now is taken by a later fold, as the slices are freed
		if up := max(bytes, 0) + max(objects, 0); up > 0 {
			err = s.credit(ctx, q, org, max(bytes, 0), max(objects, 0))
		}
		return err
	}
}
