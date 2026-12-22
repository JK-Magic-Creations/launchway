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
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The making of the ordinary object of a committed growing object (the compose job). The parts are read in order, whole, each checked
// against its stored digest and its key, and their content is uploaded through an upload session of the object's own id, one part of
// the ordinary object at a time: what is held in memory is one part of the ordinary object and its sealed form, taken from the budget
// of buffers (Config.MaxBufferedBytes), whatever the size of the object. The digest of the whole content is computed as it passes.
//
// The session is the part's own: it reserves nothing (the growing object holds the room), and its commit, in one transaction, makes
// the object, settles what it uses, marks the growing object composed, gives back the rest of what the growing object reserved, and
// schedules the removal of the parts after GrowConfig.ComposeGrace. Until that transaction a reader reads the parts; from it, the
// object. A crash at any point leaves either the growing object committed (the job runs again: it takes up the session it began, keeps
// the parts the store already holds for it, and sends the others) or composed (there is nothing left to do but the removal).

// compose is the job.
//
// Runs of it for the same object at once end in one object: a run that finds the object made by another is done, and one that met
// another run on its way is ErrBusy (the job comes again, and finds it made). Meeting another run is also this: the store says the
// upload is not there (another run completed it, and has not committed the object yet) while the store holds the whole object.
func (s *Service) compose(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	err := s.composeOnce(ctx, scope, id)
	if err == nil || errors.Is(err, ErrIntegrity) || errors.Is(err, ErrSealMode) {
		return err
	}
	state, serr := s.growingStateOf(ctx, scope, id)
	switch {
	case serr != nil:
		return errors.Join(err, serr)
	case state == GrowingComposed || state == "":
		return nil // another run made it
	case tenancy.IsDuplicate(err) || errors.Is(err, ErrSessionClosed):
		return fmt.Errorf("%w: another run is making the object: %w", ErrBusy, err)
	case errors.Is(err, store.ErrNotFound):
		completed, cerr := s.completedAtStore(ctx, scope, id)
		if cerr != nil {
			return errors.Join(err, cerr)
		}
		if completed {
			return fmt.Errorf("%w: another run completed the upload: %w", ErrBusy, err)
		}
	}
	return err
}

// completedAtStore says whether the store holds the whole object of the session of a growing object being made: its upload is gone
// because a run completed it, and that run has not committed the object yet. An upload that is gone without the object is lost, and
// is not said to be completed.
func (s *Service) completedAtStore(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (bool, error) {
	row, err := s.sessionRowOf(ctx, scope, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	spec, ok := s.cfg.Stores.get(row.Store)
	if !ok {
		return false, nil
	}
	_, lay, err := s.sessionOf(row)
	if err != nil {
		return false, err
	}
	size, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) (int64, error) { return spec.Store.Stat(ctx, row.StoreKey) })
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	return err == nil && size == lay.stored(), err
}

// growingStateOf is the state of a growing object; "" when its row is gone.
func (s *Service) growingStateOf(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (string, error) {
	var state string
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if tenancy.IsNoRows(err) {
			return nil
		}
		state = r.State
		return err
	})
	return state, err
}

func (s *Service) composeOnce(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	g, facts, err := s.composable(ctx, scope, id)
	if err != nil || g == nil {
		return err
	}
	sess, lay, err := s.composeSession(ctx, scope, *g)
	if err != nil {
		return err
	}
	digest, err := s.composeParts(ctx, scope, *g, facts, sess, lay)
	if err != nil {
		return err
	}
	if err = s.composeDigest(ctx, scope, *g, digest); err != nil {
		return err
	}
	ready, err := s.Finalize(ctx, scope, id)
	if err != nil {
		return err
	}
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		o, cerr := s.CommitTx(ctx, tx, scope, ready)
		if cerr != nil {
			return cerr
		}
		return s.markComposed(ctx, q, tx, scope, *g, o)
	})
	if err == nil {
		s.cfg.Grow.Waker.Wake(scope.Organization().ID(), id)
		s.grow.forget(scope.Organization().ID(), id)
	}
	return err
}

// composable reads the growing object a compose job is for: nil when there is nothing to make (it was made, or it is gone).
func (s *Service) composable(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (*blobdb.KernelBlobGrowing, growFacts, error) {
	var g *blobdb.KernelBlobGrowing
	var f growFacts
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		r, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if tenancy.IsNoRows(err) {
			return nil
		}
		if err != nil || r.State != GrowingCommitted {
			return err
		}
		if err = s.gate(ctx, q, scope.Organization().ID()); err != nil {
			return err
		}
		g, f = &r, growFacts{kind: r.KindName, store: r.Store, seal: r.SealMode}
		if r.SealMode == sealHosted {
			f.family, err = s.familyOf(ctx, tx, scope, r)
		}
		return err
	})
	return g, f, err
}

// composeSession takes up the session of the object if a run before this one began it and it is still open, or begins it. A session
// that ended (its time ran out, or it was aborted) is cleaned up and begun again.
func (s *Service) composeSession(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing) (blobdb.KernelBlobSession, layout, error) {
	var row blobdb.KernelBlobSession
	found := false
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		r, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: scope.Organization().ID(), ID: g.ID})
		if tenancy.IsNoRows(err) {
			return nil
		}
		row, found = r, err == nil
		return err
	})
	if err != nil {
		return row, layout{}, err
	}
	if found && (row.State != SessionOpen || !row.ExpiresAt.After(s.now())) {
		if err = s.endSession(ctx, scope, row, reasonExpired); err != nil {
			return row, layout{}, err
		}
		found = false
	}
	if !found {
		if row, err = s.beginCompose(ctx, scope, g); err != nil {
			return row, layout{}, err
		}
	}
	if row.UploadToken == nil {
		sess, _, serr := s.sessionOf(row)
		if serr != nil {
			return row, layout{}, serr
		}
		if _, err = s.startUpload(ctx, scope, sess); err != nil {
			return row, layout{}, err
		}
		if row, err = s.sessionRowOf(ctx, scope, g.ID); err != nil {
			return row, layout{}, err
		}
	}
	_, lay, err := s.sessionOf(row)
	return row, lay, err
}

func (s *Service) sessionRowOf(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (blobdb.KernelBlobSession, error) {
	var row blobdb.KernelBlobSession
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var gerr error
		row, gerr = q.GetSession(ctx, blobdb.GetSessionParams{OrgID: scope.Organization().ID(), ID: id})
		return notFound(gerr)
	})
	return row, err
}

// beginCompose makes the upload session of the ordinary object: the plan of an upload of the final size, under the placement as it
// is now, with no reservation of its own.
func (s *Service) beginCompose(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing) (blobdb.KernelBlobSession, error) {
	p := SessionParams{Kind: g.KindName, PlainSize: g.PlainSize, Holder: Holder{Name: g.HolderName, ID: g.HolderID}}
	first, version, err := s.firstLook(ctx, scope, &p, g.ID)
	if err != nil {
		return blobdb.KernelBlobSession{}, err
	}
	var row blobdb.InsertSessionParams
	err = s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		pn, perr := s.makePlan(ctx, q, scope, &p)
		switch {
		case perr != nil:
			return perr
		case pn.pl.Generation != first.pl.Generation:
			return fmt.Errorf("%w: the placement of %q changed while the object was made", ErrBusy, p.Kind)
		case pn.seal == sealClient:
			return fmt.Errorf("%w: the parts of a growing object are made an object by the control plane, and %q is now sealed by the uploader", ErrSealMode, p.Kind)
		}
		var rerr error
		if row, rerr = s.sessionRow(ctx, tx, scope, &p, g.ID, version, pn, reservation{slices: []int16{}, bytes: []int64{}, objects: []int64{}}); rerr != nil {
			return rerr
		}
		if row.StoreKey, rerr = attemptKey(scope.Organization().ID(), p.Kind, g.ID); rerr != nil {
			return rerr
		}
		if rerr = q.InsertSession(ctx, row); rerr != nil {
			return rerr
		}
		if rerr = s.enqueue(ctx, tx, scope, jobExpire, idPayload{ID: g.ID}, jobRunAt(row.ExpiresAt), dedup("blob.expire:"+g.ID.String())); rerr != nil {
			return rerr
		}
		return s.record(ctx, tx, scope, event{kind: KindSessionCreated, object: g.ID, blobKind: p.Kind, store: pn.spec.ID, size: row.Size, parts: int(row.PartCount), seal: pn.seal})
	})
	if err != nil {
		return blobdb.KernelBlobSession{}, err
	}
	return s.sessionRowOf(ctx, scope, g.ID)
}

// composeParts streams the content of the parts into the parts of the ordinary object and returns the SHA-256 of the whole content.
// A part of the ordinary object the store already holds with its recorded digest is read (its content is in the digest) and not sent
// again.
func (s *Service) composeParts(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing, f growFacts, sess blobdb.KernelBlobSession, lay layout) ([]byte, error) {
	done, err := s.recordedParts(ctx, scope, g.ID)
	if err != nil {
		return nil, err
	}
	src := &segmentReader{ctx: ctx, s: s, scope: scope, id: g.ID, f: f, pos: 0, end: g.PlainSize, whole: true}
	sum, err := s.streamParts(ctx, scope, src, sess.ID, lay, done)
	if cerr := src.Close(); err == nil && cerr != nil {
		return nil, cerr
	}
	return sum, err
}

// streamParts reads the content from src into the parts of the session, one part's buffer at a time, sending those not done.
func (s *Service) streamParts(ctx context.Context, scope tenancy.Scope, src io.Reader, session uuid.UUID, lay layout, done map[int]bool) ([]byte, error) {
	whole := sha256.New()
	need := lay.partSize
	if !s.takeBuffer(need) {
		return nil, fmt.Errorf("%w: the memory for parts being made is in use", ErrBusy)
	}
	defer s.giveBuffer(need)
	buf := make([]byte, need)
	for n := 1; n <= lay.parts(); n++ {
		part := buf[:lay.partPlain(n)]
		if _, err := io.ReadFull(src, part); err != nil {
			return nil, readFailed(err, fmt.Sprintf("reading the parts for part %d of the object", n))
		}
		whole.Write(part)
		if done[n] {
			continue
		}
		sum := sha256.Sum256(part)
		if _, err := s.UploadPart(ctx, scope, session, n, bytes.NewReader(part), int64(len(part)), hex.EncodeToString(sum[:])); err != nil {
			return nil, fmt.Errorf("sending part %d of the object: %w", n, err)
		}
	}
	return whole.Sum(nil), endOf(src)
}

// endOf checks the parts end where the object ends.
func endOf(src io.Reader) error {
	var one [1]byte
	switch n, err := src.Read(one[:]); {
	case n != 0 || err == nil:
		return fmt.Errorf("%w: the parts hold more than the object's size: %w", ErrIntegrity, errors.Join(err, errMoreBytes(n)))
	case !errors.Is(err, io.EOF):
		return readFailed(err, "reading the end of the parts")
	}
	return nil
}

// recordedParts are the parts of the session that the store holds already (their ETag is recorded).
func (s *Service) recordedParts(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (map[int]bool, error) {
	out := map[int]bool{}
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		parts, err := q.ListParts(ctx, blobdb.ListPartsParams{OrgID: scope.Organization().ID(), SessionID: id})
		for _, p := range parts {
			if p.Etag != etagPending {
				out[int(p.PartNumber)] = true
			}
		}
		return err
	})
	return out, err
}

// composeDigest records the digest of the content on the session: computed here, so verified, when the writer declared none or
// declared this one; the writer's when it declared another, as asserted, so the verifier reads the object and quarantines it
// (BLOB-12). Without a key service no digest is kept.
func (s *Service) composeDigest(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing, computed []byte) error {
	if s.cfg.Keys == nil {
		return nil
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		keep, check := computed, digestVerified
		if g.ContentCheck == digestAsserted {
			declared, oerr := s.openDigest(ctx, tx, scope, tableGrowing, g.ID, g.ContentDigestSealed)
			if oerr != nil {
				return oerr
			}
			if !sameDigest(declared, computed) {
				keep, check = declared, digestAsserted
			}
		}
		sealed, err := s.sealDigest(ctx, tx, scope, tableSessions, g.ID, keep)
		if err != nil {
			return err
		}
		_, err = q.SetSessionDigest(ctx, blobdb.SetSessionDigestParams{OrgID: org, ID: g.ID, ContentDigestSealed: sealed, ContentCheck: check})
		return err
	})
}

// markComposed is the rest of the transaction that commits the ordinary object: the growing object is composed, what it reserved and
// the object does not use goes back to the quota, the removal of its parts is scheduled after the grace, and the ledger says so.
func (s *Service) markComposed(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx, scope tenancy.Scope, g blobdb.KernelBlobGrowing, o Object) error {
	now := s.now()
	n, err := q.MarkComposed(ctx, blobdb.MarkComposedParams{OrgID: scope.Organization().ID(), ID: g.ID, Now: &now})
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("%w: the growing object is no longer committed", ErrBusy)
	}
	if o.Size > g.ReservedBytes {
		return fmt.Errorf("%w: the object holds %d bytes, more than the %d its parts reserved", errBadState, o.Size, g.ReservedBytes)
	}
	rest := trimReservation(reservation{slices: g.Slices, bytes: g.SliceBytes, objects: g.SliceObjects}, o.Size, 1)
	if err = s.release(ctx, q, scope, rest); err != nil {
		return err
	}
	if err = s.scheduleFold(ctx, tx, scope); err != nil {
		return err
	}
	if err = s.enqueue(ctx, tx, scope, jobRemoveGrowing, idPayload{ID: g.ID}, jobRunAt(now.Add(s.cfg.Grow.ComposeGrace)), dedup("blob.growing.remove:"+g.ID.String())); err != nil {
		return err
	}
	return s.record(ctx, tx, scope, event{kind: KindGrowingComposed, object: g.ID, blobKind: g.KindName, store: o.Store, size: o.Size, parts: int(g.Segments)})
}

// trimReservation is what is left of a reservation once keepBytes and keepObjects of it are kept: the bytes and objects to give
// back, slice by slice. The object made from a growing object settles what it keeps; the rest goes back.
func trimReservation(r reservation, keepBytes, keepObjects int64) reservation {
	out := reservation{slices: []int16{}, bytes: []int64{}, objects: []int64{}}
	for i, sl := range r.slices {
		b := min(r.bytes[i], keepBytes)
		o := min(r.objects[i], keepObjects)
		keepBytes, keepObjects = keepBytes-b, keepObjects-o
		if back, backObjects := r.bytes[i]-b, r.objects[i]-o; back > 0 || backObjects > 0 {
			out.slices, out.bytes, out.objects = append(out.slices, sl), append(out.bytes, back), append(out.objects, backObjects)
		}
	}
	return out
}

// removeGrowing removes the parts of a growing object that was composed (after the grace) or abandoned: a page of parts at a time, the
// bytes first and then their rows, and last the row of the object, with the return of what an abandoned one reserved and the entry
// of the ledger. A composed one whose grace has not passed is left for its job.
func (s *Service) removeGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	for {
		var g blobdb.KernelBlobGrowing
		var page []blobdb.SegmentsFromRow
		err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
			r, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
			if err != nil {
				return err
			}
			g = r
			page, err = q.SegmentsFrom(ctx, blobdb.SegmentsFromParams{OrgID: scope.Organization().ID(), ObjectID: id, FromOffset: 0, UntilOffset: r.PlainSize + 1, Batch: s.cfg.Grow.ReadPage})
			return err
		})
		if tenancy.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !removable(g, s.now(), s.cfg.Grow.ComposeGrace) {
			return nil
		}
		if len(page) == 0 {
			return s.dropGrowingRow(ctx, scope, g)
		}
		if err = s.dropSegments(ctx, scope, g, page); err != nil {
			return err
		}
	}
}

func removable(g blobdb.KernelBlobGrowing, now time.Time, grace time.Duration) bool {
	switch g.State {
	case GrowingAbandoned:
		return true
	case GrowingComposed:
		return g.ComposedAt != nil && !now.Before(g.ComposedAt.Add(grace))
	}
	return false
}

// dropSegments deletes the bytes of a page of parts and then their rows.
func (s *Service) dropSegments(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing, page []blobdb.SegmentsFromRow) error {
	spec, ok := s.cfg.Stores.get(g.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, g.Store)
	}
	org := scope.Organization().ID()
	ids := make([]uuid.UUID, 0, len(page))
	for _, p := range page {
		key := storeKey(org, g.KindName, p.ID)
		if err := storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, key) }); err != nil {
			return fmt.Errorf("deleting a part at the store: %w", err)
		}
		ids = append(ids, p.ID)
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		_, err := q.DeleteSegments(ctx, blobdb.DeleteSegmentsParams{OrgID: org, Ids: ids})
		return err
	})
}

// dropGrowingRow deletes the row of a growing object whose parts are gone, gives back what an abandoned one reserved, and records it.
func (s *Service) dropGrowingRow(ctx context.Context, scope tenancy.Scope, g blobdb.KernelBlobGrowing) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		n, err := q.DeleteGrowing(ctx, blobdb.DeleteGrowingParams{OrgID: scope.Organization().ID(), ID: g.ID})
		if err != nil || n == 0 {
			return err
		}
		if g.State == GrowingAbandoned {
			if err = s.release(ctx, q, scope, reservation{slices: g.Slices, bytes: g.SliceBytes, objects: g.SliceObjects}); err != nil {
				return err
			}
			if err = s.scheduleFold(ctx, tx, scope); err != nil {
				return err
			}
		}
		return s.record(ctx, tx, scope, event{kind: KindGrowingRemoved, object: g.ID, blobKind: g.KindName, store: g.Store, size: g.Size, parts: int(g.Segments), reason: g.State})
	})
}

// growSweep is the sweep's part for growing objects: it abandons the ones nobody wrote for GrowConfig.IdleAfter, makes the
// ordinary object of committed ones whose job was lost, and removes the parts that may go. It returns whether a batch was full.
func (s *Service) growSweep(ctx context.Context, scope tenancy.Scope) (bool, error) {
	var idle, committed, ended []uuid.UUID
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org, now := scope.Organization().ID(), s.now()
		var err error
		if idle, err = q.NextIdleGrowing(ctx, blobdb.NextIdleGrowingParams{OrgID: org, IdleBefore: now.Add(-s.cfg.Grow.IdleAfter), Batch: sweepBatch}); err != nil {
			return err
		}
		before := now.Add(-s.cfg.SweepInterval)
		if committed, err = q.NextCommittedGrowing(ctx, blobdb.NextCommittedGrowingParams{OrgID: org, Before: &before, Batch: sweepBatch}); err != nil {
			return err
		}
		graceEnd := now.Add(-s.cfg.Grow.ComposeGrace)
		ended, err = q.NextEndedGrowing(ctx, blobdb.NextEndedGrowingParams{OrgID: org, Before: &graceEnd, Batch: sweepBatch})
		return err
	})
	if err != nil {
		return false, err
	}
	abandoned := s.eachGrowing(ctx, scope, idle, "abandoning", func(ctx context.Context, id uuid.UUID) error {
		claimed, cerr := s.claimAbandoned(ctx, scope, id, nil)
		if cerr == nil && claimed {
			cerr = s.removeGrowing(ctx, scope, id)
		}
		return cerr
	})
	made := s.eachGrowing(ctx, scope, committed, "making the object", func(ctx context.Context, id uuid.UUID) error {
		cerr := s.composeOrQuarantine(ctx, scope, id)
		if cerr != nil {
			// It goes behind the others and is due again in an interval, so those that fail never keep the rest waiting.
			cerr = errors.Join(cerr, s.deferGrowing(ctx, scope, id))
		}
		return cerr
	})
	removed := s.eachGrowing(ctx, scope, ended, "removing the parts", func(ctx context.Context, id uuid.UUID) error {
		return s.removeGrowing(ctx, scope, id)
	})
	if err = s.nameQuarantined(ctx, scope); err != nil {
		return false, err
	}
	// Another round at once only after one that got somewhere: otherwise the same objects would be asked for without a pause.
	return len(idle) == sweepBatch && abandoned > 0 || len(committed) == sweepBatch && made > 0 || len(ended) == sweepBatch && removed > 0, nil
}

// storeFailuresInARow is how many objects in a row the store may fail before a pass over growing objects ends: a store that
// hangs would otherwise outlast the job.
const storeFailuresInARow = 3

// eachGrowing works on each object alone: one that fails is logged and comes again, and the others go on, until the store has
// failed several in a row. It says how many were done.
func (s *Service) eachGrowing(ctx context.Context, scope tenancy.Scope, ids []uuid.UUID, what string, do func(context.Context, uuid.UUID) error) int {
	done, failed := 0, 0
	for _, id := range ids {
		err := do(ctx, id)
		s.logGrowing(ctx, scope, id, what, err)
		switch {
		case err == nil:
			done, failed = done+1, 0
		case errors.Is(err, store.ErrTemporary), errors.Is(err, context.DeadlineExceeded), errors.Is(err, errContentMissing):
			failed++
		default:
			failed = 0
		}
		if failed == storeFailuresInARow {
			break
		}
	}
	return done
}

func (s *Service) deferGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		_, err := q.DeferGrowing(ctx, blobdb.DeferGrowingParams{OrgID: scope.Organization().ID(), ID: id, Now: ptr(s.now())})
		return err
	})
}

// logGrowing logs what the sweep could not do to one growing object; the next sweep tries again.
func (s *Service) logGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, what string, err error) {
	if err == nil {
		return
	}
	s.cfg.Logger.LogAttrs(ctx, slog.LevelError, "blob: the sweep could not finish with a growing object; the next sweep tries again",
		slog.String("organization", scope.Organization().ID().String()), slog.String("object", id.String()), slog.String("step", what),
		slog.String("error", err.Error()))
}

// composeOrQuarantine makes the ordinary object of a committed growing object. One that can never be made (a part's bytes are not
// what was written, or its kind is now sealed by the uploader) is quarantined: it is kept with its parts, an entry says why, and each
// sweep names it until an operator acts.
func (s *Service) composeOrQuarantine(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	err := s.compose(ctx, scope, id)
	var why string
	switch {
	case errors.Is(err, ErrIntegrity):
		why = reasonDoesNotOpen
	case errors.Is(err, ErrSealMode):
		why = reasonSealedByUploader
	case errors.Is(err, errContentMissing):
		lost, lerr := s.lostPart(ctx, scope, id, err)
		if lerr != nil || !lost {
			return errors.Join(err, lerr)
		}
		why = reasonDoesNotOpen
	default:
		return err
	}
	s.cfg.Logger.LogAttrs(ctx, slog.LevelError, "blob: a growing object cannot be made an object and is quarantined",
		slog.String("organization", scope.Organization().ID().String()), slog.String("object", id.String()), slog.String("reason", why),
		slog.String("error", err.Error()))
	return s.quarantineGrowing(ctx, scope, id, why)
}

// lostPart says whether bytes a making of the object did not find at its store are lost, and not a store that is not there.
func (s *Service) lostPart(ctx context.Context, scope tenancy.Scope, id uuid.UUID, cause error) (bool, error) {
	g, f, err := s.composable(ctx, scope, id)
	if err != nil || g == nil {
		return false, err
	}
	return s.missingIsLost(ctx, scope, f.store, f.kind, id, cause)
}

// quarantineGrowing sets a committed growing object apart and records why.
func (s *Service) quarantineGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID, why string) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		n, err := q.QuarantineGrowing(ctx, blobdb.QuarantineGrowingParams{OrgID: scope.Organization().ID(), ID: id, Now: ptr(s.now())})
		if err != nil || n == 0 {
			return err
		}
		if err = s.releaseLater(ctx, tx, scope, id, releaseFirst); err != nil {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindObjectQuarantined, object: id, reason: why})
	})
}

// nameQuarantined logs, at the error level, the quarantined growing objects of the Organization: they hold their room and their
// parts until they read right again or an operator acts, so each sweep says so again. It also makes sure that everything
// quarantined is going to be read again.
func (s *Service) nameQuarantined(ctx context.Context, scope tenancy.Scope) error {
	var rows []blobdb.NextQuarantinedGrowingRow
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var qerr error
		rows, qerr = q.NextQuarantinedGrowing(ctx, blobdb.NextQuarantinedGrowingParams{OrgID: scope.Organization().ID(), Batch: sweepBatch})
		return qerr
	})
	if err == nil {
		err = s.releaseQuarantined(ctx, scope, rows)
	}
	for _, r := range rows {
		s.cfg.Logger.LogAttrs(ctx, slog.LevelError, "blob: a growing object is quarantined: it could not be made an object and is kept until an operator acts",
			slog.String("organization", scope.Organization().ID().String()), slog.String("object", r.ID.String()),
			slog.Time("quarantined_at", *r.QuarantinedAt))
	}
	return err
}

// releaseQuarantined asks for the quarantined growing and ordinary objects to be read again; one already asked for is left.
func (s *Service) releaseQuarantined(ctx context.Context, scope tenancy.Scope, growing []blobdb.NextQuarantinedGrowingRow) error {
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		ids, err := q.NextQuarantinedObjects(ctx, blobdb.NextQuarantinedObjectsParams{OrgID: scope.Organization().ID(), Batch: sweepBatch})
		if err != nil {
			return err
		}
		for _, g := range growing {
			ids = append(ids, g.ID)
		}
		for _, id := range ids {
			if err := s.releaseLater(ctx, tx, scope, id, releaseEvery); err != nil {
				return err
			}
		}
		return nil
	})
}

// eraseGrowing is the erasure of one growing object of an Organization being deleted: its parts' bytes, then its rows. Nothing is
// given back to the quota: the Organization is going away.
func (s *Service) eraseGrowing(ctx context.Context, e *tenancy.Erasure, id uuid.UUID) error {
	org := e.Organization()
	for {
		var g blobdb.KernelBlobGrowing
		var page []blobdb.SegmentsFromRow
		err := e.InOrg(ctx, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
			q := blobdb.New(tx)
			r, err := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: org, ID: id})
			if err != nil {
				return err
			}
			g = r
			page, err = q.SegmentsFrom(ctx, blobdb.SegmentsFromParams{OrgID: org, ObjectID: id, FromOffset: 0, UntilOffset: r.PlainSize + 1, Batch: s.cfg.Grow.ReadPage})
			return err
		})
		if tenancy.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		spec, ok := s.cfg.Stores.get(g.Store)
		ids := make([]uuid.UUID, 0, len(page))
		for _, p := range page {
			key := storeKey(org, g.KindName, p.ID)
			if ok {
				if err = storeDo(ctx, s.cfg.StoreTimeout, func(ctx context.Context) error { return spec.Store.Delete(ctx, key) }); err != nil {
					return fmt.Errorf("deleting a part at the store: %w", err)
				}
			}
			ids = append(ids, p.ID)
		}
		err = e.InOrg(ctx, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			q := blobdb.New(tx)
			if len(ids) > 0 {
				_, derr := q.DeleteSegments(ctx, blobdb.DeleteSegmentsParams{OrgID: org, Ids: ids})
				return derr
			}
			_, derr := q.EraseGrowing(ctx, blobdb.EraseGrowingParams{OrgID: org, ID: id})
			return derr
		})
		if err != nil || len(ids) == 0 {
			return err
		}
	}
}
