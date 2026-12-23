package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// A growing object is an object of unknown final size, written in parts by one writer over a long time (the log of a pipeline step),
// readable from its start while it is written, committed once with its final size and digest, and then made an ordinary object with
// the same id. docs/architecture/blob/growing.md has the model; in short:
//
//   - Each part (a segment) is its own object at the store, under a key made of the Organization, the kind and the segment's new id,
//     sealed under a key of its own. Its row says where its content starts.
//   - Only the holder of the lease appends. The lease is a token that grows by one when another writer takes it after it ran out, so
//     a writer whose lease was taken can never append again: every append names the token, and the statement that makes it durable
//     compares it.
//   - An append is the store write of its bytes and then one transaction of one statement that inserts the segment and advances the
//     object, only where the object ends. A part sent again is answered with what is durable and is not kept twice; a part that does
//     not start where the object ends is refused with that place (OffsetError).
//   - The room of the quota is reserved in steps (GrowConfig.ReserveStep); an append that passes its object's step takes another.
//   - The commit fixes the final size and the digest; a job then streams the segments into an ordinary object, in the transaction that
//     commits it marks the growing object composed, and removes the segments after a grace. A reader sees the segments until the
//     object is committed and the object after: always one of them.

// The states of a growing object.
const (
	GrowingOpen      = "growing"
	GrowingCommitted = "committed"
	GrowingComposed  = "composed"
	GrowingAbandoned = "abandoned"
	// GrowingQuarantined: committed, but it cannot be made an object; it is kept, unreadable, until an operator acts.
	GrowingQuarantined = "quarantined"
)

// ErrFenced says the lease of a growing object is not the caller's: another writer took it, or the token was never its.
var ErrFenced = errors.New("blob: the lease of the growing object belongs to another writer")

// ErrNotGrowing says the growing object takes no more appends: it was committed or abandoned.
var ErrNotGrowing = errors.New("blob: the object is not growing")

// ErrNotAtEnd says a part does not start where the growing object ends; OffsetError says where it does.
var ErrNotAtEnd = errors.New("blob: the part does not start where the object ends")

// OffsetError is a part, or a commit, that does not fit what is durable: Received is how many bytes of content the object holds.
// The writer sends again from there. It is ErrNotAtEnd for errors.Is.
type OffsetError struct {
	Received int64
}

func (e *OffsetError) Error() string {
	return ErrNotAtEnd.Error() + ": the object holds " + strconv.FormatInt(e.Received, 10) + " bytes"
}

// Is makes an OffsetError ErrNotAtEnd.
func (*OffsetError) Is(target error) bool { return target == ErrNotAtEnd }

// GrowParams says what is about to grow.
type GrowParams struct {
	// Kind is a declared kind.
	Kind string
	// Holder is the record that will refer to the object once it is made an ordinary object.
	Holder Holder
	// Note, when set, is called in the transaction that makes the object, with the object's id and the token of its first lease, once the
	// row is written: what it writes commits with the object or not at all, and an error it returns ends the making, as one of the
	// part's own would, and is the error of CreateGrowing. A part of the kernel that must know of every object it asked for (the notes
	// of the objects Stations write) uses it; it is not for a module.
	Note func(ctx context.Context, tx tenancy.Tx, id uuid.UUID, lease int64) error
}

// Lease is what lets one writer append: the token every append names, and when it runs out unless the writer appends.
type Lease struct {
	Token     int64
	ExpiresAt time.Time
}

// Growing is the state of a growing object as a reader sees it.
type Growing struct {
	ID    uuid.UUID
	Kind  string
	State string
	// Size is how many bytes of content are durable: a read gives at most that many.
	Size int64
	// Segments is how many parts hold them.
	Segments int
	// Final says no more bytes will come: the object was committed (and Size is its final size).
	Final bool
	// ExpiresAt is when the object is removed, by the lifetime of its kind; nil while it is not known (it still grows) or never comes.
	ExpiresAt *time.Time
}

// Appended is the answer to an append: how many bytes of content the object holds now.
type Appended struct {
	Received int64
}

func growingOf(r blobdb.KernelBlobGrowing) Growing {
	return Growing{ID: r.ID, Kind: r.KindName, State: r.State, Size: r.PlainSize, Segments: int(r.Segments), Final: r.State == GrowingCommitted || r.State == GrowingComposed}
}

// CreateGrowing starts a growing object and gives its first writer the lease (token 1). The placement and the policy are checked as
// for an upload, a first step of room is reserved, and the key family of its parts is derived; all of it in one transaction with the
// entry of the ledger. A placement sealed by the uploader cannot grow: the control plane makes the object from the parts, and it
// could not read them.
func (s *Service) CreateGrowing(ctx context.Context, scope tenancy.Scope, p GrowParams) (Growing, Lease, error) {
	sp := SessionParams{Kind: p.Kind, Holder: p.Holder}
	if p.Note != nil {
		sp.Note = func(ctx context.Context, tx tenancy.Tx, id uuid.UUID) error { return p.Note(ctx, tx, id, 1) }
	}
	from := s.now()
	id, err := newID()
	if err != nil {
		return Growing{}, Lease{}, err
	}
	first, family, err := s.growLook(ctx, scope, &sp, id)
	if err != nil {
		return Growing{}, Lease{}, err
	}
	var lease Lease
	var refusal error
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		lease, refusal = s.createGrowingIn(ctx, q, tx, scope, &sp, id, family, first)
		if refusal != nil && isQuotaRefusal(refusal) {
			return s.scheduleFold(ctx, tx, scope)
		}
		return refusal
	})
	if err == nil {
		err = refusal
	}
	if err != nil {
		return Growing{}, Lease{}, err
	}
	s.grow.put(scope.Organization().ID(), id, growFacts{kind: p.Kind, store: first.spec.ID, seal: first.seal, family: family, generation: first.pl.Generation}, from)
	return Growing{ID: id, Kind: p.Kind, State: GrowingOpen}, lease, nil
}

// growLook decides a growing object in a transaction that only reads, and derives the key family of its parts when they are sealed.
func (s *Service) growLook(ctx context.Context, scope tenancy.Scope, p *SessionParams, id uuid.UUID) (plan, crypt.ObjectKeyFamily, error) {
	var pn plan
	var family crypt.ObjectKeyFamily
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		var err error
		if pn, err = s.makePlan(ctx, q, scope, p); err != nil {
			return err
		}
		if err = growable(pn); err != nil || pn.seal != sealHosted {
			return err
		}
		family, err = s.cfg.Keys.ObjectKeyFamily(ctx, tx, scope, segmentFamilyBinding(Binding{Org: scope.Organization().ID(), Object: id, Kind: p.Kind}))
		if err != nil {
			return fmt.Errorf("deriving the keys of the parts: %w", err)
		}
		return nil
	})
	return pn, family, err
}

// growable refuses a plan a growing object cannot follow: a store whose bytes never pass through the control plane, or sealing by
// the uploader.
func growable(pn plan) error {
	switch {
	case !pn.spec.carries():
		return fmt.Errorf("%w: %q; a growing object is written through the control plane", ErrNeedsDirect, pn.spec.ID)
	case pn.seal == sealClient:
		return fmt.Errorf("%w: a growing object is sealed by the control plane, and %q is sealed by the uploader", ErrSealMode, pn.decl.Kind)
	}
	return nil
}

func (s *Service) createGrowingIn(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, p *SessionParams, id uuid.UUID, family crypt.ObjectKeyFamily, first plan) (Lease, error) {
	pn, err := s.planWrite(ctx, q, tx, scope, p, first)
	if err != nil {
		return Lease{}, err
	}
	if err = s.ensureQuota(ctx, q, tx, scope); err != nil {
		return Lease{}, err
	}
	if err = s.gate(ctx, q, scope.Organization().ID()); err != nil {
		return Lease{}, err
	}
	step := s.cfg.Grow.ReserveStep
	res, err := s.reserveFor(ctx, q, scope, id, step, 1)
	if err != nil {
		return Lease{}, err
	}
	now := s.now()
	lease := Lease{Token: 1, ExpiresAt: now.Add(s.cfg.Grow.LeaseTTL)}
	row := blobdb.InsertGrowingParams{OrgID: scope.Organization().ID(), ID: id, KindName: p.Kind, Store: pn.spec.ID, SealMode: pn.seal,
		PlacementGeneration: pn.pl.Generation, HolderName: p.Holder.Name, HolderID: p.Holder.ID, LeaseUntil: lease.ExpiresAt,
		ReservedBytes: step, Slices: res.slices, SliceBytes: res.bytes, SliceObjects: res.objects, Now: now}
	if pn.seal == sealHosted {
		v := clamp32(int(family.KeyVersion()))
		row.KeyVersion = &v
	}
	if err = q.InsertGrowing(ctx, row); err != nil {
		return Lease{}, err
	}
	if p.Note != nil {
		if err = p.Note(ctx, tx, id); err != nil {
			return Lease{}, err
		}
	}
	if err = s.holdBytes(ctx, q, scope, step, 1); err != nil {
		return Lease{}, err
	}
	if err = s.scheduleFold(ctx, tx, scope); err != nil {
		return Lease{}, err
	}
	return lease, s.record(ctx, tx, scope, event{kind: KindGrowingStarted, object: id, blobKind: p.Kind, store: pn.spec.ID, seal: pn.seal,
		holder: p.Holder, size: step})
}

// TakeLease gives the lease of a growing object to a new writer once the last one's has run out (it ran out GrowConfig.LeaseTTL after
// its last append): the token grows by one, so the last writer's appends are refused from now on. A lease that is still running is
// ErrFenced; of two writers that take it at once, one gets it and the other ErrFenced. The answer says how much is durable, so the
// new writer knows where to go on from.
func (s *Service) TakeLease(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (Lease, Appended, error) {
	var lease Lease
	var at Appended
	err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		if err := s.gate(ctx, q, org); err != nil {
			return err
		}
		now := s.now()
		r, err := q.TakeLease(ctx, blobdb.TakeLeaseParams{OrgID: org, ID: id, LeaseUntil: now.Add(s.cfg.Grow.LeaseTTL), Now: now})
		if tenancy.IsNoRows(err) {
			g, gerr := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
			switch {
			case gerr != nil:
				return notFound(gerr)
			case g.State != GrowingOpen:
				return fmt.Errorf("%w: it is %s", ErrNotGrowing, g.State)
			}
			return fmt.Errorf("%w: its lease runs until %s", ErrFenced, g.LeaseExpiresAt.UTC().Format(time.RFC3339))
		}
		if err != nil {
			return err
		}
		lease, at = Lease{Token: r.LeaseToken, ExpiresAt: r.LeaseExpiresAt}, Appended{Received: r.PlainSize}
		g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
		if err != nil {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindGrowingLeaseTaken, object: id, blobKind: g.KindName, store: g.Store, token: r.LeaseToken})
	})
	return lease, at, err
}

// Append adds the part of content that starts at offset to a growing object, for the holder of the lease (token). size and
// sha256hex describe the part's plaintext and are checked as it arrives. The answer is how many bytes the object holds:
//
//   - a part that starts where the object ends is stored and made durable: offset + size;
//   - a part the object already holds at that place, with that size and digest (an append sent again), is not kept twice: what the
//     object holds;
//   - any other offset is an OffsetError with what the object holds, and the writer sends again from there;
//   - a writer whose lease was taken is ErrFenced, and an object that was committed or abandoned is ErrNotGrowing.
//
// A part of no bytes stores nothing and keeps the lease: what a writer with nothing to say sends to stay the writer.
//
// On a server that has the object in memory (GrowConfig.CacheTTL), an append is the store write and one transaction of one statement.
// The bytes of a part that is refused are deleted from the store before the answer. A server takes one part of an object at a time:
// a second sent while one is under way is ErrBusy, so the bytes at the store not yet counted in the quota are at most one part per
// object on each server.
func (s *Service) Append(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token, offset int64, body io.Reader, size int64, sha256hex string) (Appended, error) {
	return s.appendPart(ctx, scope, id, token, offset, body, size, sha256hex, nil)
}

// appendPart is Append with, for an upload in parts, the state of the running digest as it stands once the part is in: it is sealed and
// written in the statement that makes the part durable, so the row's digest state always stands for exactly the bytes it holds.
func (s *Service) appendPart(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token, offset int64, body io.Reader, size int64, sha256hex string, state []byte) (Appended, error) {
	if err := store.CheckDeclared(size, sha256hex); err != nil {
		return Appended{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	if offset < 0 || size > s.cfg.Grow.MaxSegmentSize {
		return Appended{}, fmt.Errorf("%w: a part starts at 0 or after and is at most %d bytes", ErrInvalid, s.cfg.Grow.MaxSegmentSize)
	}
	if size == 0 {
		return s.renew(ctx, scope, id, token)
	}
	org := scope.Organization().ID()
	if !s.grow.begin(org, id) {
		return Appended{}, fmt.Errorf("%w: another part of the object is being appended on this server", ErrBusy)
	}
	defer s.grow.end(org, id)
	facts, early, err := s.growFactsFor(ctx, scope, id, token, offset, size, sha256hex)
	if err != nil || early != nil {
		return orZero(early), err
	}
	seg, err := newID()
	if err != nil {
		return Appended{}, err
	}
	stored, sum, err := s.writeSegment(ctx, scope, facts, id, seg, offset, body, size, sha256hex)
	if err != nil {
		return Appended{}, err
	}
	row := segmentRow{id: seg, offset: offset, plain: size, stored: stored, sum: sum, plainHex: sha256hex, state: state}
	out, err := s.makeDurable(ctx, scope, id, token, row)
	if errors.Is(err, errStalePlacement) {
		// The placement changed since this server learned the object: learn it again (the store must still be allowed) and make the
		// bytes already written durable.
		// The facts learned again are only checked: they name the object's own store, where the bytes are, and the facts kept say
		// where to delete them if the part is still refused (a refused refresh has no facts to say it).
		s.grow.forget(org, id)
		if _, err = s.refreshFacts(ctx, scope, id); err == nil {
			out, err = s.makeDurable(ctx, scope, id, token, row)
		}
	}
	if err != nil || out.repeat {
		s.dropSegment(ctx, facts, org, seg)
	}
	if err != nil {
		return Appended{}, err
	}
	s.cfg.Grow.Waker.Wake(org, id)
	return Appended{Received: out.Received}, nil
}

// dropSegment deletes the bytes of a part that was not made durable. A delete that fails leaves bytes no row names, which the
// reconciliation removes once they are old enough; the append's answer does not depend on it.
func (s *Service) dropSegment(ctx context.Context, f growFacts, org, seg uuid.UUID) {
	spec, ok := s.cfg.Stores.get(f.store)
	if !ok {
		return
	}
	key := storeKey(org, f.kind, seg)
	if err := storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, key) }); err != nil {
		s.cfg.Logger.LogAttrs(ctx, slog.LevelWarn, "blob: the bytes of a part that was not kept could not be deleted; the reconciliation will",
			slog.String("store", f.store), slog.String("error", err.Error()))
	}
}

func orZero(a *Appended) Appended {
	if a == nil {
		return Appended{}
	}
	return *a
}

// renew is an append of nothing: the lease is kept, and the answer says how much is durable.
func (s *Service) renew(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token int64) (Appended, error) {
	var out Appended
	err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		rows, err := q.RenewLease(ctx, blobdb.RenewLeaseParams{OrgID: org, ID: id, Token: token, LeaseUntil: s.now().Add(s.cfg.Grow.LeaseTTL)})
		if err != nil {
			return err
		}
		if len(rows) == 1 {
			out.Received = rows[0]
			return nil
		}
		g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
		if err != nil {
			return notFound(err)
		}
		if g.State != GrowingOpen {
			return fmt.Errorf("%w: it is %s", ErrNotGrowing, g.State)
		}
		return ErrFenced
	})
	return out, err
}

// writeSegment stores the bytes of a part under its own key: sealed in memory (within the budget of buffers) for a sealed object,
// streamed and checked by the store for an unsealed one. It returns the stored size and the SHA-256 of the stored bytes.
func (s *Service) writeSegment(ctx context.Context, scope tenancy.Scope, f growFacts, id, seg uuid.UUID, offset int64, body io.Reader, size int64, sha256hex string) (int64, string, error) {
	spec, ok := s.cfg.Stores.get(f.store)
	if !ok {
		return 0, "", fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, f.store)
	}
	key := storeKey(scope.Organization().ID(), f.kind, seg)
	if f.seal != sealHosted {
		err := storeDo(ctx, s.cfg.PartTimeout, func(ctx context.Context) error { return spec.Store.Put(ctx, key, body, size, sha256hex) })
		return size, sha256hex, err
	}
	lay := segmentLayout(size, true)
	need := lay.stored()
	if !s.takeBuffer(need) {
		return 0, "", fmt.Errorf("%w: the memory for parts being sealed is in use", ErrBusy)
	}
	defer s.giveBuffer(need)
	sl, err := newSegmentSealer(f.family, Binding{Org: scope.Organization().ID(), Object: id, Kind: f.kind}, seg, offset, size)
	if err != nil {
		return 0, "", err
	}
	sealed, err := sl.sealStream(lay, 1, store.Verifying(body, size, sha256hex), sl.header())
	if err != nil {
		return 0, "", err
	}
	sum := store.SHA256Hex(sealed)
	err = storeDo(ctx, s.cfg.PartTimeout, func(ctx context.Context) error {
		return spec.Store.Put(ctx, key, bytes.NewReader(sealed), int64(len(sealed)), sum)
	})
	return int64(len(sealed)), sum, err
}

// segmentRow is a part about to be made durable.
type segmentRow struct {
	id            uuid.UUID
	offset, plain int64
	stored        int64
	sum, plainHex string
	// state is the state of the running digest once the part is in, for an upload in parts; nil for any other growing object.
	state []byte
}

// durable is what the transaction of an append decided: how much the object holds, and whether the part was one it held already.
type durable struct {
	Received int64
	repeat   bool
}

// errStalePlacement says the placement of the object changed since the server learned it: the server reads it again.
var errStalePlacement = errors.New("blob: the placement changed since the object was read")

// makeDurable is the one transaction of an append: the statement that inserts the part and advances the object, and only when it
// changes nothing, the reads that say why (and, once a step of room is used, the reservation of the next).
func (s *Service) makeDurable(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token int64, seg segmentRow) (durable, error) {
	checksum, err := hex.DecodeString(seg.sum)
	if err != nil || len(checksum) != sha256.Size {
		return durable{}, fmt.Errorf("%w: the digest of a part is not 64 hex digits", ErrInvalid)
	}
	var out durable
	var refusal error
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		now := s.now()
		p := blobdb.AppendSegmentParams{OrgID: org, ObjectID: id, ID: seg.id, Token: token, PlainOffset: seg.offset, PlainBytes: seg.plain, StoredBytes: seg.stored,
			Checksum: checksum, Now: now, LeaseUntil: now.Add(s.cfg.Grow.LeaseTTL), MaxSegments: s.cfg.Grow.MaxSegments, MaxSize: s.maxGrowth()}
		if serr := s.sealForAppend(ctx, tx, scope, id, seg, &p); serr != nil {
			return serr
		}
		for attempt := 0; ; attempt++ {
			n, aerr := q.AppendSegment(ctx, p)
			if aerr != nil || n == 1 {
				out.Received = seg.offset + seg.plain
				return aerr
			}
			more, why := s.whyNotAppended(ctx, q, tx, scope, id, token, seg)
			switch {
			case why != nil && isQuotaRefusal(why):
				refusal = why
				return s.scheduleFold(ctx, tx, scope)
			case why != nil:
				return why
			case more != nil:
				out = *more
				return nil
			case attempt > 0:
				return fmt.Errorf("%w: the append was refused after its room was reserved", errBadState)
			}
		}
	})
	if err == nil {
		err = refusal
	}
	return out, err
}

// sealForAppend seals what an append keeps of the part under the Organization's key: the part's digest and the running digest state of
// the whole object, so the row holds the state that stands for exactly the bytes it holds. Without a key service nothing is sealed.
func (s *Service) sealForAppend(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, seg segmentRow, p *blobdb.AppendSegmentParams) error {
	if s.cfg.Keys == nil {
		return nil
	}
	digest, err := hex.DecodeString(seg.plainHex)
	if err != nil {
		return fmt.Errorf("%w: the digest of a part is not hex", ErrInvalid)
	}
	if p.ContentDigestSealed, err = s.sealDigest(ctx, tx, scope, tableGrowingParts, seg.id, digest); err != nil {
		return err
	}
	if len(seg.state) > 0 {
		p.DigestStateSealed, err = s.sealDigestState(ctx, tx, scope, id, seg.state)
	}
	return err
}

// maxGrowth is the largest a growing object may grow: the largest object, and what the parts of an ordinary object can hold.
func (s *Service) maxGrowth() int64 {
	return min(s.cfg.MaxObjectSize, int64(store.MaxPartNumber)*s.cfg.PartSize)
}

// whyNotAppended reads the object after the append's statement changed nothing, and says why: an error to answer with, the answer to a
// part the object already holds, or (both nil) that the room was used and another step was reserved, so the statement is run again.
func (s *Service) whyNotAppended(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, token int64, seg segmentRow) (*durable, error) {
	org := scope.Organization().ID()
	g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
	if err != nil {
		return nil, notFound(err)
	}
	if err = s.gate(ctx, q, org); err != nil {
		return nil, err
	}
	if seg.offset != g.PlainSize || g.State != GrowingOpen || g.LeaseToken != token {
		return s.notAtEnd(ctx, q, tx, scope, g, token, seg)
	}
	pl, err := placementIn(ctx, q, scope, g.KindName)
	if err != nil {
		return nil, err
	}
	switch {
	case pl.Generation != g.PlacementGeneration:
		return nil, errStalePlacement
	case g.Segments >= s.cfg.Grow.MaxSegments:
		return nil, fmt.Errorf("%w: the object has %d parts, the most it may have; commit it", ErrInvalid, g.Segments)
	case g.PlainSize+seg.plain > s.maxGrowth():
		return nil, fmt.Errorf("%w: %d bytes more would pass the %d an object may have", ErrInvalid, seg.plain, s.maxGrowth())
	case g.Size+seg.stored <= g.ReservedBytes:
		return nil, fmt.Errorf("%w: the append was refused and nothing says why", errBadState)
	}
	step := max(s.cfg.Grow.ReserveStep, seg.stored)
	res, err := s.reserveFor(ctx, q, scope, id, step, 0)
	if err != nil {
		return nil, err
	}
	n, err := q.ExtendReservation(ctx, blobdb.ExtendReservationParams{OrgID: org, ID: id, Token: token, Bytes: step, Slices: res.slices, SliceBytes: res.bytes, SliceObjects: res.objects})
	if err != nil || n == 0 {
		return nil, errors.Join(err, fmt.Errorf("%w: the object changed while its room was reserved", ErrBusy))
	}
	return nil, s.holdBytes(ctx, q, scope, step, 0)
}

// notAtEnd answers an append that is not the next part from the holder of the lease: a repeat of a part the object holds, a part
// that does not start where the object ends, a writer that is not the holder, or an object that grows no more.
func (s *Service) notAtEnd(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, g blobdb.KernelBlobGrowing, token int64, seg segmentRow) (*durable, error) {
	if seg.offset+seg.plain <= g.PlainSize {
		same, err := s.holdsPart(ctx, q, tx, scope, g.ID, seg.offset, seg.plain, seg.plainHex)
		if err != nil || same {
			return &durable{Received: g.PlainSize, repeat: true}, err
		}
	}
	switch {
	case g.State != GrowingOpen:
		return nil, fmt.Errorf("%w: it is %s", ErrNotGrowing, g.State)
	case g.LeaseToken != token:
		return nil, ErrFenced
	}
	return nil, &OffsetError{Received: g.PlainSize}
}

// holdsPart says whether the object holds a part at offset with this size and this digest of its plaintext.
func (s *Service) holdsPart(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, offset, size int64, plainHex string) (bool, error) {
	p, err := q.GetSegmentAt(ctx, blobdb.GetSegmentAtParams{OrgID: scope.Organization().ID(), ObjectID: id, PlainOffset: offset})
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	if err != nil || p.PlainSize != size {
		return false, err
	}
	want, err := hex.DecodeString(plainHex)
	if err != nil {
		return false, fmt.Errorf("%w: the digest of a part is not hex", ErrInvalid)
	}
	if p.ContentDigestSealed.IsZero() {
		return sameDigest(p.Checksum, want), nil // unsealed and kept without a key service: the stored bytes are the plaintext
	}
	have, err := s.openDigest(ctx, tx, scope, tableGrowingParts, p.ID, p.ContentDigestSealed)
	if err != nil {
		return false, err
	}
	return sameDigest(have, want), nil
}

// CommitGrowing ends the growth of an object, for the holder of the lease: size must be what is durable (an OffsetError says what
// is), and digest, when given, is the SHA-256 of the whole plaintext the writer declares (sealed and kept as asserted; the object made
// from the parts is checked against it). Nothing is appended after. A job then makes the ordinary object, with the same id, from the
// parts. A commit repeated after it succeeded succeeds.
func (s *Service) CommitGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token, size int64, digest []byte) (Growing, error) {
	if len(digest) != 0 && len(digest) != sha256.Size {
		return Growing{}, fmt.Errorf("%w: the content digest is %d bytes, not %d", ErrInvalid, len(digest), sha256.Size)
	}
	var out Growing
	err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		if err := s.gate(ctx, q, org); err != nil {
			return err
		}
		now := s.now()
		p := blobdb.CommitGrowingParams{OrgID: org, ID: id, Token: token, PlainSize: size, Now: &now, ContentCheck: digestNone}
		if len(digest) != 0 {
			sealed, err := s.sealDigest(ctx, tx, scope, tableGrowing, id, digest)
			if err != nil {
				return err
			}
			p.ContentDigestSealed, p.ContentCheck = sealed, digestAsserted
		}
		n, err := q.CommitGrowing(ctx, p)
		if err != nil {
			return err
		}
		g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
		if err != nil {
			return notFound(err)
		}
		out = growingOf(g)
		if n == 0 {
			return committedAlready(g, token, size)
		}
		if err = s.enqueue(ctx, tx, scope, jobCompose, idPayload{ID: id}, dedup("blob.compose:"+id.String())); err != nil {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindGrowingCommitted, object: id, blobKind: g.KindName, store: g.Store, size: g.PlainSize, parts: int(g.Segments)})
	})
	if err == nil {
		s.cfg.Grow.Waker.Wake(scope.Organization().ID(), id)
	}
	return out, err
}

// committedAlready answers a commit whose statement changed nothing: the same commit again succeeds; anything else says why not.
func committedAlready(g blobdb.KernelBlobGrowing, token, size int64) error {
	switch {
	case (g.State == GrowingCommitted || g.State == GrowingComposed) && g.PlainSize == size && g.LeaseToken == token:
		return nil
	case g.State != GrowingOpen:
		return fmt.Errorf("%w: it is %s", ErrNotGrowing, g.State)
	case g.LeaseToken != token:
		return ErrFenced
	}
	return &OffsetError{Received: g.PlainSize}
}

// endGrowing ends a growing object of a module without its writer (see Units.EndIn).
func (s *Service) endGrowing(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, module string, id uuid.UUID, h Holder) (Growing, error) {
	org, q, now := scope.Organization().ID(), blobdb.New(tx), s.now()
	if err := s.gate(ctx, q, org); err != nil {
		return Growing{}, err
	}
	g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
	if err != nil {
		return Growing{}, notFound(err)
	}
	if !strings.HasPrefix(g.KindName, module+"-") || h.Name != module || g.HolderName != h.Name || g.HolderID != h.ID {
		return Growing{}, ErrNotFound
	}
	n, err := q.EndGrowing(ctx, blobdb.EndGrowingParams{OrgID: org, ID: id, HolderName: h.Name, HolderID: h.ID, Now: &now})
	if err != nil {
		return Growing{}, err
	}
	if n == 0 {
		return s.stateIn(ctx, q, org, id) // it was ended before, or given up
	}
	if g, err = q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id}); err != nil {
		return Growing{}, notFound(err)
	}
	if err = s.enqueue(ctx, tx, scope, jobCompose, idPayload{ID: id}, dedup("blob.compose:"+id.String())); err != nil {
		return Growing{}, err
	}
	return growingOf(g), s.record(ctx, tx, scope, event{kind: KindGrowingCommitted, object: id, blobKind: g.KindName, store: g.Store, size: g.PlainSize, parts: int(g.Segments)})
}

// AbandonGrowing gives a growing object up, for the holder of the lease: it takes no more appends, its parts are removed and its room
// is given back. A growing object nobody writes for GrowConfig.IdleAfter, its lease run out, is abandoned by the sweep the same way.
func (s *Service) AbandonGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token int64) error {
	claimed, err := s.claimAbandoned(ctx, scope, id, &token)
	if err != nil {
		return err
	}
	if !claimed {
		return s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
			g, gerr := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
			switch {
			case gerr != nil:
				return notFound(gerr)
			case g.State != GrowingOpen:
				return fmt.Errorf("%w: it is %s", ErrNotGrowing, g.State)
			}
			return ErrFenced
		})
	}
	return s.removeGrowing(ctx, scope, id)
}

// claimAbandoned moves a growing object to abandoned: by its writer (token), or, with no token, when no part was appended to it for
// GrowConfig.IdleAfter, whether or not its writer still renews the lease.
func (s *Service) claimAbandoned(ctx context.Context, scope tenancy.Scope, id uuid.UUID, token *int64) (bool, error) {
	claimed := false
	err := s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		now := s.now()
		n, err := q.AbandonGrowing(ctx, blobdb.AbandonGrowingParams{OrgID: scope.Organization().ID(), ID: id, Token: token, IdleBefore: now.Add(-s.cfg.Grow.IdleAfter)})
		if err != nil || n == 0 {
			return err
		}
		claimed = true
		g, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil {
			return err
		}
		reason := "idle"
		if token != nil {
			reason = "writer"
		}
		return s.record(ctx, tx, scope, event{kind: KindGrowingAbandoned, object: id, blobKind: g.KindName, store: g.Store, size: g.PlainSize, reason: reason})
	})
	if claimed {
		s.cfg.Grow.Waker.Wake(scope.Organization().ID(), id)
	}
	return claimed, err
}
