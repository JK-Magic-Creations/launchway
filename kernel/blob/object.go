package blob

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Object is a committed object. Nothing in it is content: ids, sizes, the store, states and the checksum of the stored bytes.
type Object struct {
	ID    uuid.UUID
	Kind  string
	Store string
	State string
	// Size is the stored size (the sealed stream when sealed); PlainSize is the content's.
	Size, PlainSize int64
	// Checksum is the SHA-256 of the stored bytes when ChecksumAlg is AlgSHA256, and the root of the checksums of the parts when it
	// is AlgSHA256Parts. For a sealed object the stored bytes are ciphertext.
	Checksum    []byte
	ChecksumAlg string
	PartSize    int64
	Parts       int
	SealMode    string
	// ContentCheck says how the SHA-256 of the plaintext, which is kept sealed, was checked: "verified" (this part computed it from
	// the bytes, or read the object and found it right), "asserted" (the uploader declared it and nothing has checked it yet),
	// "mismatch" (it was checked and found wrong: the object is set apart) or "none". Only a verified digest finds content again.
	ContentCheck string
	// ContentScope is the scope the content can be found again in (FindByContent), or nil.
	ContentScope   *uuid.UUID
	IsCache        bool
	SourceObjectID *uuid.UUID
	// RetainUntil is when the retention period ends; zero for none.
	RetainUntil time.Time
	CreatedAt   time.Time

	storeKey   string
	keyVersion *int32
}

func objectOf(r blobdb.KernelBlobObject) Object {
	o := Object{ID: r.ID, Kind: r.KindName, Store: r.Store, State: r.State, Size: r.Size, PlainSize: r.PlainSize, Checksum: r.Checksum, ChecksumAlg: r.ChecksumAlg,
		PartSize: r.PartSize, Parts: int(r.PartCount), SealMode: r.SealMode, ContentCheck: r.ContentCheck, ContentScope: r.ContentScope, IsCache: r.IsCache,
		SourceObjectID: r.SourceObjectID, CreatedAt: r.CreatedAt, storeKey: r.StoreKey, keyVersion: r.KeyVersion}
	if r.RetentionEndsAt != nil {
		o.RetainUntil = *r.RetentionEndsAt
	}
	return o
}

// listed is an object of a page of a listing.
func listed(r blobdb.ListObjectsRow) Object {
	return objectOf(blobdb.KernelBlobObject{OrgID: r.OrgID, ID: r.ID, KindName: r.KindName, State: r.State, Store: r.Store, StoreKey: r.StoreKey, Size: r.Size,
		PlainSize: r.PlainSize, Checksum: r.Checksum, ChecksumAlg: r.ChecksumAlg, PartSize: r.PartSize, PartCount: r.PartCount, SealMode: r.SealMode,
		KeyVersion: r.KeyVersion, ContentCheck: r.ContentCheck, ContentScope: r.ContentScope, IsCache: r.IsCache, SourceObjectID: r.SourceObjectID,
		RetentionEndsAt: r.RetentionEndsAt, CreatedAt: r.CreatedAt})
}

// link adds a reference to an object that was just made, in the caller's transaction.
func (s *Service) link(ctx context.Context, q *blobdb.Queries, org, object uuid.UUID, h Holder) error {
	id, err := newID()
	if err != nil {
		return err
	}
	return q.InsertRef(ctx, blobdb.InsertRefParams{OrgID: org, ID: id, ObjectID: object, HolderName: h.Name, HolderID: h.ID, Now: s.now()})
}

// readable is an object that may be read: live and with at least one reference.
func (*Service) readable(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID) (blobdb.KernelBlobObject, error) {
	r, err := q.GetObject(ctx, blobdb.GetObjectParams{OrgID: org, ID: id})
	if err != nil {
		return r, notFound(err)
	}
	if r.State != objLive {
		return r, ErrNotFound
	}
	if r.QuarantinedAt != nil {
		return r, ErrQuarantined
	}
	has, err := q.HasRef(ctx, blobdb.HasRefParams{OrgID: org, ObjectID: id})
	if err != nil {
		return r, err
	}
	if !has {
		return r, ErrNotFound
	}
	return r, nil
}

// Get reads an object of the Organization: not found when it is not live, has no reference, or belongs to another Organization.
func (s *Service) Get(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (Object, error) {
	var out Object
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, err := s.readable(ctx, q, scope.Organization().ID(), id)
		out = objectOf(r)
		return err
	})
	return out, err
}

// List returns one page of the live objects of a kind, in the order of their ids (which is the order they were made), after the
// id given (uuid.Nil for the first page). limit is at most MaxPage. The second result is the id to pass for the next page, or
// uuid.Nil at the end.
func (s *Service) List(ctx context.Context, scope tenancy.Scope, kind string, after uuid.UUID, limit int) ([]Object, uuid.UUID, error) {
	if _, err := s.kinds.get(kind); err != nil {
		return nil, uuid.Nil, err
	}
	if limit < 1 || limit > MaxPage {
		return nil, uuid.Nil, fmt.Errorf("%w: a page is 1..%d objects", ErrInvalid, MaxPage)
	}
	var out []Object
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		rows, err := q.ListObjects(ctx, blobdb.ListObjectsParams{OrgID: scope.Organization().ID(), KindName: kind, After: after, PageSize: clamp32(limit)})
		for _, r := range rows {
			out = append(out, listed(r))
		}
		return err
	})
	next := uuid.Nil
	if len(out) == limit {
		next = out[len(out)-1].ID
	}
	return out, next, err
}

// Link makes a record of the caller a holder of an object, in the caller's transaction: the object lives while some record
// holds it. A tombstoned object cannot be linked, so a reference never points at bytes that are going.
func (s *Service) Link(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, h Holder) error {
	if err := h.valid(); err != nil {
		return err
	}
	q := blobdb.New(tx)
	if err := s.gate(ctx, q, scope.Organization().ID()); err != nil {
		return err
	}
	org := scope.Organization().ID()
	o, err := lockShared(ctx, q, org, id)
	if err != nil {
		return err
	}
	if err = s.link(ctx, q, org, id, h); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindObjectLinked, object: o.ID, holder: h})
}

// Unlink lets go of an object, in the caller's transaction. When the last holder lets go, the object is a candidate for
// collection: a job takes it later, checks again that nothing holds it, and tombstones it.
func (s *Service) Unlink(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, h Holder) error {
	if err := h.valid(); err != nil {
		return err
	}
	q := blobdb.New(tx)
	org := scope.Organization().ID()
	if err := s.gate(ctx, q, org); err != nil {
		return err
	}
	n, err := q.DeleteRef(ctx, blobdb.DeleteRefParams{OrgID: org, ObjectID: id, HolderName: h.Name, HolderID: h.ID})
	if err != nil || n == 0 {
		return err
	}
	if err = s.candidate(ctx, tx, scope, id, s.now()); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindObjectUnlinked, object: id, holder: h})
}

// candidate puts an object up for collection at a time and makes sure a job will look.
func (s *Service) candidate(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, due time.Time) error {
	cid, err := newID()
	if err != nil {
		return err
	}
	if err = blobdb.New(tx).InsertCandidate(ctx, blobdb.InsertCandidateParams{OrgID: scope.Organization().ID(), ID: cid, ObjectID: id, DueAt: due, Now: s.now()}); err != nil {
		return err
	}
	return s.enqueue(ctx, tx, scope, jobCollect, foldPayload{}, jobRunAt(due), dedup("blob.collect:"+due.UTC().Format(time.RFC3339)))
}

// PlaceHold puts a hold of the customer on an object, in the caller's transaction: h is the record that holds it (a legal case,
// say), whose reason is kept there and not here. While any hold is on the object, nothing deletes it, and while any hold of the
// Organization is active its deletion is refused. Placing the same hold twice is one hold.
func (s *Service) PlaceHold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, h Holder) error {
	if err := h.valid(); err != nil {
		return err
	}
	q := blobdb.New(tx)
	org := scope.Organization().ID()
	if err := s.gate(ctx, q, org); err != nil {
		return err
	}
	if _, err := lockShared(ctx, q, org, id); err != nil {
		return err
	}
	hid, err := newID()
	if err != nil {
		return err
	}
	if err = q.InsertHold(ctx, blobdb.InsertHoldParams{OrgID: org, ID: hid, ObjectID: id, HolderName: h.Name, HolderID: h.ID, HolderKind: holderCustomer, Now: s.now()}); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindHoldPlaced, object: id, holder: h})
}

// ReleaseHold releases a hold. The object is then a candidate for collection if nothing refers to it.
func (s *Service) ReleaseHold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, h Holder) error {
	if err := h.valid(); err != nil {
		return err
	}
	q := blobdb.New(tx)
	if err := s.gate(ctx, q, scope.Organization().ID()); err != nil {
		return err
	}
	now := s.now()
	n, err := q.ReleaseHold(ctx, blobdb.ReleaseHoldParams{OrgID: scope.Organization().ID(), ObjectID: id, HolderName: h.Name, HolderID: h.ID, HolderKind: holderCustomer, Now: &now})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	if err = s.candidate(ctx, tx, scope, id, now); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindHoldReleased, object: id, holder: h})
}

// Delete deletes an object now: it is tombstoned (it can no longer be read), and a job removes the bytes after the grace. It
// refuses while a record refers to it (ErrReferenced: the holders let go first, which is what makes it a candidate for collection
// anyway), while cache objects are made from it (ErrIsSource), while a legal hold is on it (ErrHeld) and while its retention has
// not ended (ErrRetained). It does not wait for a request that holds the object: that is ErrBusy. Deleting a tombstoned object is
// not an error.
func (s *Service) Delete(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		q := blobdb.New(tx)
		org := scope.Organization().ID()
		if err := s.gate(ctx, q, org); err != nil {
			return err
		}
		l, err := lockObject(ctx, q, org, id)
		if err != nil {
			return err
		}
		if l.State != objLive {
			return nil
		}
		if err = s.deletable(ctx, q, org, id, l.RetentionEndsAt, l.QuarantinedAt); err != nil {
			return err
		}
		referenced, err := q.HasRef(ctx, blobdb.HasRefParams{OrgID: org, ObjectID: id})
		if err != nil {
			return err
		}
		if referenced {
			return ErrReferenced
		}
		return s.tombstone(ctx, q, tx, scope, id, l.KindName, l.SourceObjectID)
	})
}

// lockObject locks an object for change without waiting: an object another request holds is ErrBusy, one that does not exist
// ErrNotFound.
func lockObject(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID) (blobdb.LockObjectRow, error) {
	l, err := q.LockObject(ctx, blobdb.LockObjectParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return l, absentOrBusy(ctx, q, org, id)
	}
	return l, err
}

// lockShared is lockObject for a share lock, on a live object.
func lockShared(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID) (blobdb.LockObjectSharedRow, error) {
	l, err := q.LockObjectShared(ctx, blobdb.LockObjectSharedParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return l, absentOrBusy(ctx, q, org, id)
	}
	return l, err
}

// absentOrBusy says why a lock that does not wait found no row: the object is not there, or is not live (ErrNotFound), or another
// request holds it (ErrBusy).
func absentOrBusy(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID) error {
	o, err := q.GetObject(ctx, blobdb.GetObjectParams{OrgID: org, ID: id})
	switch {
	case tenancy.IsNoRows(err), err == nil && o.State != objLive:
		return ErrNotFound
	case err != nil:
		return err
	}
	return fmt.Errorf("%w: another request holds the object", ErrBusy)
}

// deletable checks the holds and the retention of an object whose row is locked.
func (s *Service) deletable(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID, retain, quarantined *time.Time) error {
	if quarantined != nil {
		return fmt.Errorf("%w: since %s", ErrQuarantined, quarantined.UTC().Format(time.RFC3339))
	}
	holds, err := q.CountActiveHolds(ctx, blobdb.CountActiveHoldsParams{OrgID: org, ObjectID: id})
	if err != nil {
		return err
	}
	if holds > 0 {
		return ErrHeld
	}
	if retain != nil && retain.After(s.now()) {
		return fmt.Errorf("%w: until %s", ErrRetained, retain.UTC().Format(time.RFC3339))
	}
	return nil
}

// tombstone marks a locked, live object deleted and schedules the removal of its bytes. It refuses while cache objects are made
// from it, so a cache object is never the only copy of anything, and when the object is itself a cache object it makes its
// source a candidate for collection again (the source may have been waiting for this one to go).
func (s *Service) tombstone(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, kind string, source *uuid.UUID) error {
	org := scope.Organization().ID()
	dependents, err := q.HasCacheDependents(ctx, blobdb.HasCacheDependentsParams{OrgID: org, ObjectID: id})
	if err != nil {
		return err
	}
	if dependents {
		return ErrIsSource
	}
	pol, err := s.policyFor(ctx, q, scope, kind)
	if err != nil {
		return err
	}
	now := s.now()
	removeAfter := now.Add(pol.Undo)
	if _, err = q.TombstoneObject(ctx, blobdb.TombstoneObjectParams{OrgID: org, ID: id, Now: &now, RemoveAt: &removeAfter}); err != nil {
		if tenancy.IsNoRows(err) {
			return nil // another request tombstoned it first
		}
		return err
	}
	if source != nil {
		if err = s.candidate(ctx, tx, scope, *source, now); err != nil {
			return err
		}
	}
	if err = s.enqueue(ctx, tx, scope, jobRemove, idPayload{ID: id}, jobRunAt(removeAfter), dedup("blob.remove:"+id.String())); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindObjectTombstoned, object: id})
}
