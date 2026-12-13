package blob

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Ready is an upload that the store has finished and whose digest is known: what CommitTx needs to write the object. It is made
// by Finalize, outside any transaction, so the one transaction that commits holds no call to a store.
type Ready struct {
	sess     blobdb.KernelBlobSession
	checksum []byte
	alg      string
	done     *Object
}

// Finalize finishes the upload at the store and checks it: every part is there with the size the layout fixes, the store holds
// an object of the size declared, and the digest of the object follows from the digests the parts were checked with. It reads
// no byte of the object. If the session was already committed it says so (CommitTx then returns the object).
func (s *Service) Finalize(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (*Ready, error) {
	var row blobdb.KernelBlobSession
	var parts []blobdb.ListPartsRow
	err := s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		r, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: org, ID: id})
		if err != nil {
			return notFound(err)
		}
		row = r
		if r.State != SessionOpen {
			return nil
		}
		parts, err = q.ListParts(ctx, blobdb.ListPartsParams{OrgID: org, SessionID: id})
		return err
	})
	if err != nil {
		return nil, err
	}
	if row.State == SessionCommitted {
		o, gerr := s.Get(ctx, scope, id)
		return &Ready{sess: row, done: &o}, gerr
	}
	if row.State != SessionOpen || !row.ExpiresAt.After(s.now()) {
		return nil, fmt.Errorf("%w: it is %s", ErrSessionClosed, row.State)
	}
	_, lay, err := s.sessionOf(row)
	if err != nil {
		return nil, err
	}
	checksum, alg, list, err := checkParts(lay, parts)
	if err != nil {
		return nil, err
	}
	if err = s.finishAtStore(ctx, row, lay, list); err != nil {
		return nil, err
	}
	return &Ready{sess: row, checksum: checksum, alg: alg}, nil
}

// checkParts checks that the parts are the whole of the layout and returns the checksum of the object.
func checkParts(lay layout, parts []blobdb.ListPartsRow) ([]byte, string, []store.Part, error) {
	if len(parts) != lay.parts() {
		return nil, "", nil, fmt.Errorf("%w: %d of %d parts have arrived", ErrIncomplete, len(parts), lay.parts())
	}
	digests := make([][]byte, len(parts))
	list := make([]store.Part, len(parts))
	for i, p := range parts {
		n := i + 1
		switch {
		case int(p.PartNumber) != n:
			return nil, "", nil, fmt.Errorf("%w: part %d is missing", ErrIncomplete, n)
		case p.Etag == etagPending:
			return nil, "", nil, fmt.Errorf("%w: part %d has not been confirmed", ErrIncomplete, n)
		case p.Size != lay.partStored(n):
			return nil, "", nil, fmt.Errorf("%w: part %d has %d bytes, not %d", ErrIncomplete, n, p.Size, lay.partStored(n))
		}
		digests[i], list[i] = p.Checksum, store.Part{Number: n, ETag: p.Etag, Size: p.Size, SHA256: hex.EncodeToString(p.Checksum)}
	}
	if len(parts) == 1 {
		return digests[0], AlgSHA256, list, nil
	}
	return PartsRoot(lay.partSize, digests), AlgSHA256Parts, list, nil
}

// finishAtStore completes the multipart upload and checks the size of what the store holds.
func (s *Service) finishAtStore(ctx context.Context, row blobdb.KernelBlobSession, lay layout, list []store.Part) error {
	spec, ok := s.cfg.Stores.get(row.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, row.Store)
	}
	if row.UploadToken == nil {
		return fmt.Errorf("%w: the upload was never started at the store", ErrIncomplete)
	}
	if err := storeDo(ctx, s.completeTimeout(lay.stored()), func(ctx context.Context) error {
		return spec.Store.CompleteUpload(ctx, row.StoreKey, *row.UploadToken, list)
	}); err != nil {
		return fmt.Errorf("completing the upload at the store: %w", err)
	}
	size, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) (int64, error) { return spec.Store.Stat(ctx, row.StoreKey) })
	if err != nil {
		return fmt.Errorf("%w: the store does not hold the object: %w", ErrIncomplete, err)
	}
	if size != lay.stored() {
		return fmt.Errorf("%w: the store holds %d bytes, the upload declared %d", ErrIntegrity, size, lay.stored())
	}
	return s.checkClientHeader(ctx, row, spec)
}

// checkClientHeader looks at the first bytes of an object the uploader sealed: they must be the header of this part's format and
// belong to this object. It is all that can be checked without the key (the control plane never has it), so bytes that were
// stored unsealed are found, but a client that seals badly is not: that is for the client to answer for, and the documentation says so.
func (s *Service) checkClientHeader(ctx context.Context, row blobdb.KernelBlobSession, spec StoreSpec) error {
	if row.SealMode != sealClient || !spec.carries() {
		return nil
	}
	r, err := s.openAtStore(ctx, spec, row.StoreKey, 0, HeaderSize)
	if err != nil {
		return err
	}
	var hdr [HeaderSize]byte
	_, err = io.ReadFull(r, hdr[:])
	err = errors.Join(err, r.Close())
	if err != nil {
		return fmt.Errorf("%w: reading the header of the sealed object: %w", ErrIntegrity, err)
	}
	prefix, _, err := parseHeader(hdr[:])
	if err != nil {
		return err
	}
	if want := noncePrefix(row.ID); prefix != want {
		return fmt.Errorf("%w: the header does not belong to this object", ErrIntegrity)
	}
	return nil
}

// CommitTx makes the object, in the transaction of the caller: the session goes from open to committed (only one commit can win
// it, and not after its time is up), the object row, the reference of the holder, the settling of the quota and the audit record
// are written, and the caller's own rows (the record that refers to the object) are in the same commit. A session that was
// already committed returns its object.
func (s *Service) CommitTx(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r *Ready) (Object, error) {
	if r.done != nil {
		return *r.done, nil
	}
	q := blobdb.New(tx)
	org := scope.Organization().ID()
	if err := s.gate(ctx, q, org); err != nil {
		return Object{}, err
	}
	now := s.now()
	n, err := q.CommitSession(ctx, blobdb.CommitSessionParams{OrgID: org, ID: r.sess.ID, Now: &now})
	if err != nil {
		return Object{}, err
	}
	if n == 0 {
		return s.alreadyCommitted(ctx, q, org, r.sess.ID)
	}
	if err = s.recheckAtCommit(ctx, q, scope, r); err != nil {
		return Object{}, err
	}
	o := blobdb.InsertObjectParams{OrgID: org, ID: r.sess.ID, KindName: r.sess.KindName, Store: r.sess.Store, StoreKey: r.sess.StoreKey, Size: r.sess.Size,
		PlainSize: r.sess.PlainSize, Checksum: r.checksum, ChecksumAlg: r.alg, PartSize: r.sess.PartSize, PartCount: r.sess.PartCount, SealMode: r.sess.SealMode,
		KeyVersion: r.sess.KeyVersion, ContentCheck: r.sess.ContentCheck, ContentScope: r.sess.ContentScope, IsCache: r.sess.IsCache, SourceObjectID: r.sess.SourceObjectID, Now: &now}
	if err = s.carryDigest(ctx, tx, scope, r.sess, &o); err != nil {
		return Object{}, err
	}
	if r.sess.RetentionDays > 0 {
		until := now.Add(time.Duration(r.sess.RetentionDays) * 24 * time.Hour)
		o.RetentionEndsAt = &until
	}
	if r.sess.LifetimeDays > 0 {
		exp := now.Add(time.Duration(r.sess.LifetimeDays) * 24 * time.Hour)
		o.ExpiresAt = &exp
	}
	if err = q.InsertObject(ctx, o); err != nil {
		return Object{}, err
	}
	if err = s.link(ctx, q, org, r.sess.ID, Holder{Name: r.sess.HolderName, ID: r.sess.HolderID}); err != nil {
		return Object{}, err
	}
	if err = s.settle(ctx, q, scope, r.sess.Size); err != nil {
		return Object{}, err
	}
	if err = s.scheduleFold(ctx, tx, scope); err != nil {
		return Object{}, err
	}
	if err = s.scheduleVerify(ctx, tx, scope, o); err != nil {
		return Object{}, err
	}
	if err = s.record(ctx, tx, scope, event{kind: KindObjectCommitted, object: r.sess.ID, blobKind: r.sess.KindName, store: r.sess.Store, size: r.sess.Size,
		parts: int(r.sess.PartCount), seal: r.sess.SealMode, alg: r.alg}); err != nil {
		return Object{}, err
	}
	return objectOf(blobdb.KernelBlobObject{OrgID: org, ID: o.ID, KindName: o.KindName, State: objLive, Store: o.Store, StoreKey: o.StoreKey, Size: o.Size, PlainSize: o.PlainSize,
		Checksum: o.Checksum, ChecksumAlg: o.ChecksumAlg, PartSize: o.PartSize, PartCount: o.PartCount, SealMode: o.SealMode, KeyVersion: o.KeyVersion, ContentCheck: o.ContentCheck,
		ContentScope: o.ContentScope, IsCache: o.IsCache, SourceObjectID: o.SourceObjectID, RetentionEndsAt: o.RetentionEndsAt, CreatedAt: now}), nil
}

// carryDigest moves the digest of the plaintext the session holds to the object: opened from the session's row, sealed again for
// the object's (a sealed value opens only for the row it was sealed for), and blind-indexed so the content can be found again.
func (s *Service) carryDigest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, sess blobdb.KernelBlobSession, o *blobdb.InsertObjectParams) error {
	if sess.ContentDigestSealed.IsZero() {
		o.ContentCheck = digestNone
		return nil
	}
	digest, err := s.openDigest(ctx, tx, scope, tableSessions, sess.ID, sess.ContentDigestSealed)
	if err != nil {
		return fmt.Errorf("opening the digest of the content: %w", err)
	}
	if o.ContentDigestSealed, err = s.sealDigest(ctx, tx, scope, tableObjects, sess.ID, digest); err != nil {
		return err
	}
	if sess.ContentScope != nil {
		o.ContentDigestBidx, err = s.blindDigest(ctx, tx, scope, *sess.ContentScope, digest)
	}
	return err
}

// alreadyCommitted answers a commit that lost the race to another commit of the same session with the object the winner made; a
// session that is closed or expired is ErrSessionClosed.
func (*Service) alreadyCommitted(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID) (Object, error) {
	sess, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: org, ID: id})
	if err == nil && sess.State == SessionCommitted {
		o, gerr := q.GetObject(ctx, blobdb.GetObjectParams{OrgID: org, ID: id})
		if gerr == nil {
			return objectOf(o), nil
		}
		err = gerr
	}
	return Object{}, errors.Join(err, fmt.Errorf("%w: it was committed, closed or expired meanwhile", ErrSessionClosed))
}

// recheckAtCommit looks again, in the transaction that commits, at what may have changed since the upload began: the placement
// still allows the store the bytes are in (a store taken out of the policy is not written to, and its upload is not made an
// object), and the source of a cache object is still there and stays there (it is locked against deletion for the transaction).
func (s *Service) recheckAtCommit(ctx context.Context, q *blobdb.Queries, scope tenancy.Scope, r *Ready) error {
	pl, err := placementIn(ctx, q, scope, r.sess.KindName)
	if err != nil {
		return err
	}
	spec, ok := s.cfg.Stores.get(r.sess.Store)
	if !ok {
		return fmt.Errorf("%w: the store %q is not registered", ErrForbiddenStore, r.sess.Store)
	}
	if err = pl.allows(spec); err != nil {
		return err
	}
	if err = spec.usableBy(scope.Organization().ID()); err != nil {
		return err
	}
	if r.sess.SourceObjectID != nil {
		if _, err = lockShared(ctx, q, scope.Organization().ID(), *r.sess.SourceObjectID); err != nil {
			return fmt.Errorf("the source of the cache object: %w", err)
		}
	}
	return nil
}

// Commit finishes the upload and makes the object, in a transaction of its own. A commit that is repeated after it succeeded
// returns the same object. A digest the caller declared for the whole object (for a single-part upload, the SHA-256 of the
// stored bytes) can be passed to check it; an empty one checks nothing.
func (s *Service) Commit(ctx context.Context, scope tenancy.Scope, id uuid.UUID) (Object, error) {
	r, err := s.Finalize(ctx, scope, id)
	if err != nil {
		return Object{}, err
	}
	var out Object
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var cerr error
		out, cerr = s.CommitTx(ctx, tx, scope, r)
		return cerr
	})
	return out, err
}

// ChecksumEquals says whether an object's checksum is the one given: the whole-object checksum of the stored bytes, computed the
// way this part does.
func (o Object) ChecksumEquals(d []byte) bool { return bytes.Equal(o.Checksum, d) }

// completeTimeout is how long completing an upload of size bytes may take: the fixed bound for a call to a store, and for each
// gibibyte more, what a store that joins the parts itself (the filesystem copies them) needs, so the time allowed grows with the
// work and a large object is not cut off by a bound made for a small one.
func (s *Service) completeTimeout(size int64) time.Duration {
	return s.cfg.StoreTimeout + time.Duration(size>>30+1)*s.cfg.CompletePerGiB
}

// scheduleVerify asks for the check of the digest an uploader asserted, when this part can make it (it cannot read inside an object a
// client sealed).
func (s *Service) scheduleVerify(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, o blobdb.InsertObjectParams) error {
	if o.ContentCheck != digestAsserted || o.SealMode == sealClient {
		return nil
	}
	return s.enqueue(ctx, tx, scope, jobVerify, foldPayload{}, dedup("blob.verify"))
}
