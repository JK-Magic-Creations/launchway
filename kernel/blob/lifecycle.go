package blob

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// What an object lives through after it is committed, besides being read: it can be used (which renews the lifetime of a kind that
// counts from the last use), it can end by itself (its lifetime), it can be deleted and taken back (the undo window), it can be
// checked (the plaintext digest the uploader declared), and an Organization can be suspended (a platform hold).

// policyFor is the policy of a kind for the Organization of the scope.
func (s *Service) policyFor(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, kind string) (Policy, error) {
	d, err := s.kinds.get(kind)
	if err != nil {
		return Policy{}, err
	}
	pl, err := placementIn(ctx, q, scope, kind)
	if errors.Is(err, ErrNoPlacement) {
		return policyOf(d, Placement{}), nil
	}
	if err != nil {
		return Policy{}, err
	}
	return policyOf(d, pl), nil
}

// Policy tells what an Organization's placement and the kind settle for objects of the kind.
func (s *Service) Policy(ctx context.Context, scope tenancy.Scope, kind string) (Policy, error) {
	var out Policy
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var perr error
		out, perr = s.policyFor(ctx, q, scope, kind)
		return perr
	})
	return out, err
}

// ---- suspension and the platform's holds ----

// PlatformDoor is how the part knows that a call comes from the platform and not from an Organization: the program that makes the
// service gives it a door that says yes only to a request that came through the admin door. With none, no platform hold can be
// placed or lifted.
type PlatformDoor interface {
	AllowPlatform(ctx context.Context) error
}

// ContentScopes is the authority over content scopes (the repositories content is found again in). The actor of the request is in
// ctx. A scope the actor may not read, and one that does not exist, are both false: the caller cannot tell them apart. An error is a
// failure to answer.
type ContentScopes interface {
	// MayRead says whether the actor may find and read content in the content scope.
	MayRead(ctx context.Context, scope tenancy.Scope, contentScope uuid.UUID) (bool, error)
	// MayWrite says whether the actor may add content to the content scope.
	MayWrite(ctx context.Context, scope tenancy.Scope, contentScope uuid.UUID) (bool, error)
}

// errNoContentScopes refuses a content scope when the part was made without an authority over them.
func errNoContentScopes() error {
	return fmt.Errorf("%w: content scopes need Config.ContentScopes", ErrInvalid)
}

// The holders of a hold: the Organization (customer) or the platform.
const (
	holderCustomer = "customer"
	holderPlatform = "platform"
)

func (s *Service) platformOnly(ctx context.Context) error {
	if s.cfg.PlatformDoor == nil {
		return fmt.Errorf("%w: no platform door is configured", ErrNotPlatform)
	}
	if err := s.cfg.PlatformDoor.AllowPlatform(ctx); err != nil {
		return fmt.Errorf("%w: %w", ErrNotPlatform, err)
	}
	return nil
}

// PlacePlatformHold suspends the Organization of the scope: while the hold is active it can be read and nothing can be written (no
// upload, no commit, no link or unlink, no deletion, no change of a placement, no hold of its own), no lifetime ends, no object is
// removed, and its deletion is refused. Only a call through the platform's door may do it, in the caller's transaction: h is the
// platform's record of the case (a legal hold, an investigation), which keeps the reason. Placing the same hold twice is one hold.
func (s *Service) PlacePlatformHold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, h Holder) error {
	if err := s.platformOnly(ctx); err != nil {
		return err
	}
	if err := h.valid(); err != nil {
		return err
	}
	hid, err := newID()
	if err != nil {
		return err
	}
	q := blobdb.New(tx)
	if err = q.InsertHold(ctx, blobdb.InsertHoldParams{OrgID: scope.Organization().ID(), ID: hid, ObjectID: uuid.Nil, HolderName: h.Name, HolderID: h.ID, HolderKind: holderPlatform, Now: s.now()}); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindSuspended, holder: h})
}

// ReleasePlatformHold lifts a platform hold. Only a call through the platform's door may do it. The Organization is writable again
// when no platform hold is left.
func (s *Service) ReleasePlatformHold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, h Holder) error {
	if err := s.platformOnly(ctx); err != nil {
		return err
	}
	if err := h.valid(); err != nil {
		return err
	}
	now := s.now()
	n, err := blobdb.New(tx).ReleaseHold(ctx, blobdb.ReleaseHoldParams{OrgID: scope.Organization().ID(), ObjectID: uuid.Nil, HolderName: h.Name, HolderID: h.ID, HolderKind: holderPlatform, Now: &now})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return s.record(ctx, tx, scope, event{kind: KindSuspensionReleased, holder: h})
}

// Suspended says whether a platform hold is active on the Organization.
func (s *Service) Suspended(ctx context.Context, scope tenancy.Scope) (bool, error) {
	return s.suspended(ctx, scope)
}

func (s *Service) suspended(ctx context.Context, scope tenancy.Scope) (bool, error) {
	var held int64
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var qerr error
		held, qerr = q.IsSuspended(ctx, scope.Organization().ID())
		return qerr
	})
	return held > 0, err
}

// gate is the check every request that changes an Organization makes first, in the transaction that changes it: the Organization has
// no platform hold on it (ErrSuspended). That the Organization is not being deleted is the door's: a change that is still running
// when the deletion begins commits before the deletion's lock is taken, and one that starts after it is refused (tenancy.ErrGone).
func (*Service) gate(ctx context.Context, q *blobdb.Queries, org uuid.UUID) error {
	held, err := q.IsSuspended(ctx, org)
	if err != nil {
		return err
	}
	if held > 0 {
		return ErrSuspended
	}
	return nil
}

// ---- undo ----

// Restore takes back a deleted object while its undo window is open. The object is live again and has no reference; link it to
// a record in the same transaction, or it is collected again. ErrNotFound says there is nothing to take back: the object never
// existed, was never deleted, or its window is over.
func (s *Service) Restore(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	q := blobdb.New(tx)
	org := scope.Organization().ID()
	if err := s.gate(ctx, q, org); err != nil {
		return err
	}
	n, err := q.RestoreObject(ctx, blobdb.RestoreObjectParams{OrgID: org, ID: id, Now: ptr(s.now())})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: nothing to take back", ErrNotFound)
	}
	if err = s.candidate(ctx, tx, scope, id, s.now().Add(busyRetry)); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindObjectRestored, object: id})
}

func ptr[T any](v T) *T { return &v }

// ---- lifetimes ----

// expireBatch is how many objects whose lifetime is over one run of the sweep deletes.
const expireBatch = 50

// expireDue deletes the objects whose lifetime is over (a hold keeps one, a retention keeps it until it ends, a cache object that
// others were made from stays a day more). It says how many it looked at.
func (s *Service) expireDue(ctx context.Context, scope tenancy.Scope) (int, error) {
	var due []blobdb.NextExpiredRow
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var qerr error
		due, qerr = q.NextExpired(ctx, blobdb.NextExpiredParams{OrgID: scope.Organization().ID(), Now: ptr(s.now()), Batch: expireBatch})
		return qerr
	})
	if err != nil {
		return 0, err
	}
	for _, o := range due {
		err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return s.expireOne(ctx, blobdb.New(tx), tx, scope, o.ID)
		})
		if err != nil {
			return 0, fmt.Errorf("ending the lifetime of the object %s: %w", o.ID, err)
		}
	}
	return len(due), nil
}

func (s *Service) expireOne(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	org := scope.Organization().ID()
	l, err := lockObject(ctx, q, org, id)
	switch {
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrBusy):
		return nil
	case err != nil:
		return err
	case l.State != objLive:
		return nil
	}
	switch derr := s.deletable(ctx, q, org, id, l.RetentionEndsAt, l.QuarantinedAt); {
	case derr == nil:
	case errors.Is(derr, ErrRetained):
		_, err = q.SetExpiry(ctx, blobdb.SetExpiryParams{OrgID: org, ID: id, ExpiresAt: l.RetentionEndsAt})
		return err
	default:
		return nil // held or quarantined: not ours to end
	}
	switch terr := s.tombstone(ctx, q, tx, scope, id, l.KindName, l.SourceObjectID); {
	case errors.Is(terr, ErrIsSource):
		_, err = q.SetExpiry(ctx, blobdb.SetExpiryParams{OrgID: org, ID: id, ExpiresAt: ptr(s.now().Add(24 * time.Hour))})
		return err
	case terr != nil:
		return terr
	}
	if _, err = q.DeleteRefsOfObject(ctx, blobdb.DeleteRefsOfObjectParams{OrgID: org, ObjectID: id}); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindObjectExpired, object: id, blobKind: l.KindName, reason: "lifetime"})
}

// ---- use ----

// maxNotedUses bounds the memory the notes of use take; a use beyond it is not noted (the lifetime of that object is not renewed by
// that read, which a cache can live with).
const maxNotedUses = 100_000

// useBook is the objects read since the last time the uses were written: a read does not write a row, the sweep of the Organization
// writes the uses of many reads in one statement for each kind.
type useBook struct {
	mu      sync.Mutex
	entries map[uuid.UUID]map[string]map[uuid.UUID]time.Time // Organization, kind, object: the first time it was read since the last flush
	n       int
}

// noteUse remembers that an object of a kind that counts its lifetime from its last use was read.
func (s *Service) noteUse(scope tenancy.Scope, o Object) {
	d, err := s.kinds.get(o.Kind)
	if err != nil || d.LifetimeFrom != LifetimeFromLastUse {
		return
	}
	org := scope.Organization().ID()
	b := &s.uses
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.entries == nil {
		b.entries = map[uuid.UUID]map[string]map[uuid.UUID]time.Time{}
	}
	kinds := b.entries[org]
	if kinds == nil {
		kinds = map[string]map[uuid.UUID]time.Time{}
		b.entries[org] = kinds
	}
	ids := kinds[o.Kind]
	if ids == nil {
		ids = map[uuid.UUID]time.Time{}
		kinds[o.Kind] = ids
	}
	if _, seen := ids[o.ID]; !seen && b.n < maxNotedUses {
		ids[o.ID] = s.now()
		b.n++
	}
}

func (b *useBook) take(org uuid.UUID) map[string]map[uuid.UUID]time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	got := b.entries[org]
	delete(b.entries, org)
	for _, ids := range got {
		b.n -= len(ids)
	}
	return got
}

// flushUses writes the noted uses of the Organization: for each kind one statement that records when the objects were last used
// and moves the end of their lifetime. The time written for a kind is the earliest read noted, so a lifetime is never made longer
// than the reads that happened allow.
func (s *Service) flushUses(ctx context.Context, scope tenancy.Scope) error {
	org := scope.Organization().ID()
	taken := s.uses.take(org)
	for kind, ids := range taken {
		err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
			pol, perr := s.policyFor(ctx, q, scope, kind)
			if perr != nil || pol.LifetimeDays == 0 {
				return perr
			}
			var list []uuid.UUID
			var first time.Time
			for id, at := range ids {
				list = append(list, id)
				if first.IsZero() || at.Before(first) {
					first = at
				}
			}
			_, terr := q.TouchObjects(ctx, blobdb.TouchObjectsParams{OrgID: org, Ids: list, KindName: kind, UsedAt: first, ExpiresAt: first.Add(time.Duration(pol.LifetimeDays) * 24 * time.Hour)})
			return terr
		})
		if err != nil {
			return fmt.Errorf("writing the uses of %s: %w", kind, err)
		}
	}
	return nil
}

// ---- the plaintext digest ----

// verifyBatch is how many objects one run of the verifier reads; each is read whole.
const verifyBatch = 5

// verifyAsserted reads the objects whose plaintext digest was only asserted and settles them: right, the digest is verified; wrong
// (or the bytes do not open), the object is quarantined and the event is recorded (a quarantined object is never deleted by a job). It
// says how many it looked at.
func (s *Service) verifyAsserted(ctx context.Context, scope tenancy.Scope) (int, error) {
	var due []blobdb.NextAssertedRow
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var qerr error
		due, qerr = q.NextAsserted(ctx, blobdb.NextAssertedParams{OrgID: scope.Organization().ID(), Batch: verifyBatch})
		return qerr
	})
	if err != nil {
		return 0, err
	}
	// One that cannot be read now does not keep the others waiting.
	var failed []error
	for _, o := range due {
		if err = s.verifyOne(ctx, scope, o.ID); err != nil {
			failed = append(failed, fmt.Errorf("verifying the object %s: %w", o.ID, err))
		}
	}
	return len(due), errors.Join(failed...)
}

func (s *Service) verifyOne(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	var o blobdb.KernelBlobObject
	var declared []byte
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		var gerr error
		o, gerr = q.GetObject(ctx, blobdb.GetObjectParams{OrgID: scope.Organization().ID(), ID: id})
		if gerr != nil || o.State != objLive || o.ContentCheck != digestAsserted {
			return gerr
		}
		declared, gerr = s.openDigest(ctx, tx, scope, tableObjects, id, o.ContentDigestSealed)
		return gerr
	})
	if tenancy.IsNoRows(err) || err == nil && (o.State != objLive || o.ContentCheck != digestAsserted) {
		return nil
	}
	if err != nil {
		return err
	}
	sum, rerr := s.plaintextDigest(ctx, scope, objectOf(o))
	switch {
	case rerr == nil && sameDigest(sum, declared):
		return s.settleDigest(ctx, scope, id, true, "")
	case rerr == nil:
		return s.settleDigest(ctx, scope, id, false, reasonNotDeclared)
	case errors.Is(rerr, ErrIntegrity):
		return s.settleDigest(ctx, scope, id, false, reasonDoesNotOpen)
	case errors.Is(rerr, errContentMissing):
		return s.quarantineIfLost(ctx, scope, o.Store, o.KindName, id, rerr)
	default:
		return rerr // the store or the key service could not be reached: try again
	}
}

// plaintextDigest reads the content of an object whole and hashes it.
func (s *Service) plaintextDigest(ctx context.Context, scope tenancy.Scope, o Object) ([]byte, error) {
	spec, ok := s.cfg.Stores.get(o.Store)
	if !ok {
		return nil, fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, o.Store)
	}
	if !spec.carries() {
		return nil, fmt.Errorf("%w: %q", ErrNeedsDirect, spec.ID)
	}
	var r io.ReadCloser
	var err error
	if o.SealMode == sealHosted {
		r, err = s.openHosted(ctx, scope, spec, o, 0, -1)
	} else {
		r, err = s.openStored(ctx, spec, o, 0, -1)
	}
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	_, err = io.Copy(h, r)
	return h.Sum(nil), errors.Join(err, r.Close())
}

// The reasons an object is set apart, as its entry records them.
const (
	reasonNotDeclared = "not-the-declared-content"
	reasonDoesNotOpen = "does-not-open"
	// reasonSealedByUploader: a growing object whose kind is now sealed by the uploader cannot be made an object by the platform.
	reasonSealedByUploader = "sealed-by-the-uploader"
)

// settleDigest records the outcome of a verification.
func (s *Service) settleDigest(ctx context.Context, scope tenancy.Scope, id uuid.UUID, ok bool, why string) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		if ok {
			n, err := q.VerifyObject(ctx, blobdb.VerifyObjectParams{OrgID: org, ID: id})
			if err != nil || n == 0 {
				return err
			}
			return s.record(ctx, tx, scope, event{kind: KindObjectVerified, object: id})
		}
		n, err := q.QuarantineObject(ctx, blobdb.QuarantineObjectParams{OrgID: org, ID: id, Now: ptr(s.now())})
		if err != nil || n == 0 {
			return err
		}
		if err = s.releaseLater(ctx, tx, scope, id, releaseFirst); err != nil {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindObjectQuarantined, object: id, reason: why})
	})
}

// ---- content in a scope ----

// FindByContent looks for a live object of the Organization whose plaintext SHA-256 is digest, within one content scope: the
// repository the caller names. The part asks Config.ContentScopes whether the actor may read it, and a scope the actor may not read
// answers exactly as one where nothing is found, so the answer says nothing about content the actor cannot see. There is no lookup
// that spans scopes or Organizations: the scope is required and is part of the blind index itself (equal content in two scopes has
// two unrelated indexes), the statement names the Organization, and only digests this part verified are found, never one that was
// only asserted. The bool says whether one was found.
func (s *Service) FindByContent(ctx context.Context, scope tenancy.Scope, contentScope uuid.UUID, digest []byte) (Object, bool, error) {
	if contentScope == uuid.Nil || len(digest) != sha256.Size {
		return Object{}, false, fmt.Errorf("%w: a lookup by content names a scope and a SHA-256", ErrInvalid)
	}
	if s.cfg.ContentScopes == nil {
		return Object{}, false, errNoContentScopes()
	}
	if may, err := s.cfg.ContentScopes.MayRead(ctx, scope, contentScope); err != nil || !may {
		return Object{}, false, err
	}
	var out Object
	var found bool
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		candidates, berr := s.blindCandidates(ctx, tx, scope, contentScope, digest)
		if berr != nil || len(candidates) == 0 {
			return berr
		}
		id, qerr := q.FindByContent(ctx, blobdb.FindByContentParams{OrgID: org, ContentScope: contentScope, Candidates: candidates})
		if tenancy.IsNoRows(qerr) {
			return nil
		}
		if qerr != nil {
			return qerr
		}
		r, rerr := s.readable(ctx, q, org, id)
		if errors.Is(rerr, ErrNotFound) {
			return nil
		}
		out, found = objectOf(r), rerr == nil
		return rerr
	})
	return out, found, err
}

// lifecycleRound is the part of the sweep that is about the life of the objects: the uses read since the last round are written,
// the objects whose lifetime is over are deleted and a few whose digest was only asserted are checked. A suspended Organization is
// not changed by it. more says that a batch was full and another round is due at once.
func (s *Service) lifecycleRound(ctx context.Context, scope tenancy.Scope) (more bool, err error) {
	if suspended, serr := s.suspended(ctx, scope); serr != nil || suspended {
		return false, serr
	}
	if err = s.flushUses(ctx, scope); err != nil {
		return false, err
	}
	expired, err := s.expireDue(ctx, scope)
	if err != nil {
		return false, err
	}
	checked, err := s.verifyAsserted(ctx, scope)
	return expired == expireBatch || checked == verifyBatch, err
}

// verifyJob is the job: it checks a batch of the objects whose digest was only asserted, and enqueues itself again while there are
// more. A store or key service that cannot be reached is an error, and the queue runs the job again.
func (s *Service) verifyJob(ctx context.Context, scope tenancy.Scope) error {
	if suspended, err := s.suspended(ctx, scope); err != nil || suspended {
		return err
	}
	n, err := s.verifyAsserted(ctx, scope)
	if err != nil || n < verifyBatch {
		return err
	}
	return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return s.enqueue(ctx, tx, scope, jobVerify, foldPayload{}, dedup("blob.verify"))
	})
}

// quarantineIfLost sets an object apart whose store says it does not hold the bytes, when they are lost and not only out of
// reach; otherwise it answers the failure of the read.
func (s *Service) quarantineIfLost(ctx context.Context, scope tenancy.Scope, storeID, kind string, id uuid.UUID, rerr error) error {
	lost, err := s.missingIsLost(ctx, scope, storeID, kind, id, rerr)
	if err != nil || !lost {
		return errors.Join(rerr, err)
	}
	return s.settleDigest(ctx, scope, id, false, reasonDoesNotOpen)
}
