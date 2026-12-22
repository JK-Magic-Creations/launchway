package blob

import (
	"context"
	"crypto/sha256"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// What is set apart is read again: after an hour, and then daily while it stays so. Content that reads right is put back, so a
// quarantine that a fault caused does not outlast the fault.
const (
	releaseFirst = time.Hour
	releaseEvery = 24 * time.Hour
)

func (s *Service) releaseLater(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, after time.Duration) error {
	return s.enqueue(ctx, tx, scope, jobRelease, idPayload{ID: id}, jobRunAt(s.now().Add(after)), dedup("blob.release:"+id.String()))
}

// releaseQuarantine reads a quarantined object again and puts it back if it is right; while it is not, or cannot be read, it asks again in
// a day. An object that is no longer quarantined needs nothing.
func (s *Service) releaseQuarantine(ctx context.Context, scope tenancy.Scope, id uuid.UUID) error {
	found, done, rerr := s.releaseGrowing(ctx, scope, id)
	if !found && rerr == nil {
		done, rerr = s.releaseObject(ctx, scope, id)
	}
	if done && rerr == nil {
		return nil
	}
	if rerr != nil {
		s.logGrowing(ctx, scope, id, "reading it again", rerr)
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, _ *blobdb.Queries, tx tenancy.Tx) error {
		return s.releaseLater(ctx, tx, scope, id, releaseEvery)
	})
}

// releaseGrowing handles a quarantined growing object: found says the id is one, done that it was put back to be made an
// object.
func (s *Service) releaseGrowing(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (found, done bool, err error) {
	var g blobdb.KernelBlobGrowing
	var f growFacts
	err = s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		r, rerr := q.GetGrowing(ctx, blobdb.GetGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if tenancy.IsNoRows(rerr) {
			return nil
		}
		if rerr != nil || r.State != GrowingQuarantined {
			return rerr
		}
		g, found, f = r, true, growFacts{kind: r.KindName, store: r.Store, seal: r.SealMode}
		if r.SealMode == sealHosted {
			f.family, rerr = s.familyOf(ctx, tx, scope, r)
		}
		return rerr
	})
	if err != nil || !found {
		return false, false, err
	}
	// One whose kind is now sealed by the uploader reads right and can still not be made an object.
	p := SessionParams{Kind: g.KindName, PlainSize: g.PlainSize, Holder: Holder{Name: g.HolderName, ID: g.HolderID}}
	first, _, err := s.firstLook(ctx, scope, &p, g.ID)
	if err != nil || first.seal == sealClient {
		return true, false, err
	}
	src := &segmentReader{ctx: ctx, s: s, scope: scope, id: g.ID, f: f, end: g.PlainSize, whole: true}
	read, err := io.Copy(sha256.New(), src)
	if cerr := src.Close(); err == nil {
		err = cerr
	}
	if err != nil || read != g.PlainSize {
		return true, false, err
	}
	return true, true, s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		n, err := q.ReleaseGrowing(ctx, blobdb.ReleaseGrowingParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil || n == 0 {
			return err
		}
		if err = s.enqueue(ctx, tx, scope, jobCompose, idPayload{ID: id}, dedup("blob.compose:"+id.String())); err != nil {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindObjectReleased, object: id})
	})
}

// releaseObject handles a quarantined ordinary object: done is true when it was put back or there is nothing to put back.
func (s *Service) releaseObject(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (bool, error) {
	var o blobdb.KernelBlobObject
	var declared []byte
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		var err error
		o, err = q.GetObject(ctx, blobdb.GetObjectParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil || o.State != objLive || o.ContentCheck != digestMismatch {
			return err
		}
		declared, err = s.openDigest(ctx, tx, scope, tableObjects, id, o.ContentDigestSealed)
		return err
	})
	if tenancy.IsNoRows(err) || err == nil && (o.State != objLive || o.ContentCheck != digestMismatch) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	sum, err := s.plaintextDigest(ctx, scope, objectOf(o))
	if err != nil || !sameDigest(sum, declared) {
		return false, err
	}
	return true, s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		n, err := q.ReleaseObject(ctx, blobdb.ReleaseObjectParams{OrgID: scope.Organization().ID(), ID: id})
		if err != nil || n == 0 {
			return err
		}
		return s.record(ctx, tx, scope, event{kind: KindObjectReleased, object: id})
	})
}
