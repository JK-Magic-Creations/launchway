package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// PartInfo is a part as recorded.
type PartInfo struct {
	Number int
	// Size is the size of the part as stored; Checksum is the SHA-256 of the stored bytes, in hex.
	Size     int64
	Checksum string
	ETag     string
}

// etagPending marks a part that a signed URL was issued for and whose bytes have not been confirmed.
const etagPending = "pending"

// UploadPart sends one part of an upload through the control plane. size and sha256hex describe the body: for an unsealed or a
// hosted-sealed upload the plaintext of the part, whose size the layout fixes; for a client-sealed upload the stored bytes of
// the part. The bytes are checked as they arrive against both. A hosted-sealed part is sealed chunk by chunk as it
// arrives into a buffer of the size of the sealed part (the digest of the sealed bytes has to be known before the first byte
// is written), and the buffers of all requests together are held to MaxBufferedBytes: a request that finds no room is told
// ErrBusy. The digest of a part is recorded once, before its bytes are written, and never changes.
func (s *Service) UploadPart(ctx context.Context, scope tenancy.Scope, id uuid.UUID, n int, body io.Reader, size int64, sha256hex string) (PartInfo, error) {
	if err := store.CheckDeclared(size, sha256hex); err != nil {
		return PartInfo{}, fmt.Errorf("%w: %w", ErrInvalid, err)
	}
	row, spec, lay, err := s.openSession(ctx, scope, id)
	if err != nil {
		return PartInfo{}, err
	}
	if !spec.carries() {
		return PartInfo{}, fmt.Errorf("%w: %q", ErrNeedsDirect, spec.ID)
	}
	if err = checkPartNumber(lay, n); err != nil {
		return PartInfo{}, err
	}
	var info PartInfo
	if row.SealMode == sealHosted {
		info, err = s.uploadHosted(ctx, scope, row, spec, lay, n, body, size, sha256hex)
	} else {
		info, err = s.uploadStreamed(ctx, scope, row, spec, lay, n, body, size, sha256hex)
	}
	if err != nil {
		return PartInfo{}, err
	}
	return info, s.recordPart(ctx, scope, row, info)
}

func checkPartNumber(lay layout, n int) error {
	if n < 1 || n > lay.parts() {
		return fmt.Errorf("%w: part %d is outside 1..%d", ErrInvalid, n, lay.parts())
	}
	return nil
}

// uploadStreamed hands the body to the store as it arrives; the store checks size and digest. The digest is recorded first, so a
// part cannot be written twice with different content.
func (s *Service) uploadStreamed(ctx context.Context, scope tenancy.Scope, row blobdb.KernelBlobSession, spec StoreSpec, lay layout, n int, body io.Reader, size int64, sha256hex string) (PartInfo, error) {
	if size != lay.partStored(n) {
		return PartInfo{}, fmt.Errorf("%w: part %d is %d bytes, the layout says %d", ErrInvalid, n, size, lay.partStored(n))
	}
	if err := s.claimPart(ctx, scope, row, n, size, sha256hex); err != nil {
		return PartInfo{}, err
	}
	etag, err := s.putPart(ctx, row, spec, n, body, size, sha256hex)
	if err != nil {
		return PartInfo{}, err
	}
	if row.SealMode == sealNone {
		if err = s.noteContentDigest(ctx, scope, row, lay, sha256hex); err != nil {
			return PartInfo{}, err
		}
	}
	return PartInfo{Number: n, Size: size, Checksum: sha256hex, ETag: etag}, nil
}

func (s *Service) putPart(ctx context.Context, row blobdb.KernelBlobSession, spec StoreSpec, n int, body io.Reader, size int64, sha256hex string) (string, error) {
	if row.UploadToken == nil {
		return "", fmt.Errorf("%w: the upload has not been started at the store", ErrBusy)
	}
	return storeCall(ctx, s.cfg.PartTimeout, func(ctx context.Context) (string, error) {
		return spec.Store.UploadPart(ctx, row.StoreKey, *row.UploadToken, n, body, size, sha256hex)
	})
}

// uploadHosted reads the plaintext of the part chunk by chunk (checking its size and digest as it goes), seals it, records the
// digest of the sealed part and only then stores it. Two requests that send different plaintext for one part seal it under the
// same nonces, so only the one whose sealed digest is recorded may write; the other is refused, and what it sealed is dropped.
func (s *Service) uploadHosted(ctx context.Context, scope tenancy.Scope, row blobdb.KernelBlobSession, spec StoreSpec, lay layout, n int, body io.Reader, size int64, sha256hex string) (PartInfo, error) {
	if size != lay.partPlain(n) {
		return PartInfo{}, fmt.Errorf("%w: part %d is %d bytes, the layout says %d", ErrInvalid, n, size, lay.partPlain(n))
	}
	need := lay.partStored(n)
	if !s.takeBuffer(need) {
		return PartInfo{}, fmt.Errorf("%w: the memory for parts being sealed is in use", ErrBusy)
	}
	defer s.giveBuffer(need)
	sl, err := s.openSealer(ctx, scope, row.KindName, row.ID, row.KeyVersion, lay)
	if err != nil {
		return PartInfo{}, err
	}
	sealed, err := sl.sealStream(lay, n, store.Verifying(body, size, sha256hex), sl.header())
	if err != nil {
		return PartInfo{}, err
	}
	sum := store.SHA256Hex(sealed)
	if err = s.claimPart(ctx, scope, row, n, int64(len(sealed)), sum); err != nil {
		return PartInfo{}, err
	}
	etag, err := s.putPart(ctx, row, spec, n, bytes.NewReader(sealed), int64(len(sealed)), sum)
	if err != nil {
		return PartInfo{}, err
	}
	if err = s.noteContentDigest(ctx, scope, row, lay, sha256hex); err != nil {
		return PartInfo{}, err
	}
	return PartInfo{Number: n, Size: int64(len(sealed)), Checksum: sum, ETag: etag}, nil
}

// noteContentDigest records the digest of the plaintext as verified when the object is one part whose plaintext this part has
// seen and checked (an object of several parts has a digest per part, and a digest of the whole is not known to the part that
// carries one of them): sealed for the session's row, so the database never holds it in the clear. An uploader's assertion that
// differs is an integrity error. Without a key service no digest is kept.
func (s *Service) noteContentDigest(ctx context.Context, scope tenancy.Scope, sess blobdb.KernelBlobSession, lay layout, plainSHA256 string) error {
	id := sess.ID
	if lay.parts() != 1 || s.cfg.Keys == nil {
		return nil
	}
	digest, err := hex.DecodeString(plainSHA256)
	if err != nil || len(digest) != sha256.Size {
		return fmt.Errorf("%w: the digest is not a SHA-256 in hex", ErrInvalid)
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		r, gerr := sameSession(ctx, q, org, sess)
		if gerr != nil {
			return gerr
		}
		switch r.ContentCheck {
		case digestVerified:
			return nil
		case digestAsserted:
			declared, oerr := s.openDigest(ctx, tx, scope, tableSessions, id, r.ContentDigestSealed)
			if oerr != nil {
				return oerr
			}
			if !sameDigest(declared, digest) {
				return fmt.Errorf("%w: the content is not the one the uploader declared", ErrIntegrity)
			}
		}
		sealed, serr := s.sealDigest(ctx, tx, scope, tableSessions, id, digest)
		if serr != nil {
			return serr
		}
		rows, uerr := q.SetContentDigest(ctx, blobdb.SetContentDigestParams{OrgID: org, ID: id, ContentDigestSealed: sealed, Was: r.ContentCheck, StoreKey: sess.StoreKey})
		if uerr != nil || rows == 1 {
			return uerr
		}
		// Another request with this part (whose checksum is fixed by its claim, so its content is this one) got there first.
		now, gerr := sameSession(ctx, q, org, sess)
		if gerr == nil && now.ContentCheck != digestVerified {
			return fmt.Errorf("%w: the upload changed while its content was checked", ErrBusy)
		}
		return gerr
	})
}

// takeBuffer takes n bytes of the budget for buffers of parts being sealed; false when they are not there.
func (s *Service) takeBuffer(n int64) bool {
	if s.buffered.Add(n) > s.cfg.MaxBufferedBytes {
		s.buffered.Add(-n)
		return false
	}
	return true
}

func (s *Service) giveBuffer(n int64) { s.buffered.Add(-n) }

// claimPart records the digest of a part, if the session is open. The first digest recorded for a part is its digest for good:
// a claim with another digest is refused, whatever has or has not been written.
func (s *Service) claimPart(ctx context.Context, scope tenancy.Scope, sess blobdb.KernelBlobSession, n int, size int64, sha256hex string) error {
	id := sess.ID
	digest, err := hex.DecodeString(sha256hex)
	if err != nil || len(digest) != sha256.Size {
		return fmt.Errorf("%w: the digest of a part is not 64 hex digits", ErrInvalid)
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		org := scope.Organization().ID()
		if gerr := s.gate(ctx, q, org); gerr != nil {
			return gerr
		}
		r, gerr := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: org, ID: id})
		if gerr != nil {
			return notFound(gerr)
		}
		if r.StoreKey != sess.StoreKey {
			return errAnotherSession()
		}
		if r.State != SessionOpen || !r.ExpiresAt.After(s.now()) {
			return fmt.Errorf("%w: it is %s", ErrSessionClosed, r.State)
		}
		pid, err := newID()
		if err != nil {
			return err
		}
		rows, err := q.ClaimPart(ctx, blobdb.ClaimPartParams{OrgID: org, ID: pid, SessionID: id, StoreKey: sess.StoreKey, PartNumber: clamp32(n), Size: size, Checksum: digest, Etag: etagPending,
			Now: s.now()})
		if err != nil || rows == 1 {
			return err
		}
		// No row: the part was claimed before, or the session was ended or replaced since it was read.
		have, err := q.GetPart(ctx, blobdb.GetPartParams{OrgID: org, SessionID: id, PartNumber: clamp32(n)})
		if tenancy.IsNoRows(err) {
			return errAnotherSession()
		}
		if err != nil {
			return err
		}
		if !bytes.Equal(have.Checksum, digest) || have.Size != size {
			return fmt.Errorf("%w: part %d has another digest recorded; a part cannot be replaced by different content, abort and start again", ErrInvalid, n)
		}
		return nil
	})
}

// recordPart marks a part whose digest was claimed as stored, with the ETag the store gave, if the session is still open.
func (s *Service) recordPart(ctx context.Context, scope tenancy.Scope, sess blobdb.KernelBlobSession, p PartInfo) error {
	id := sess.ID
	digest, err := hex.DecodeString(p.Checksum)
	if err != nil {
		return fmt.Errorf("%w: the digest of a part is not hex", ErrInvalid)
	}
	return s.tx(ctx, scope, false, func(ctx context.Context, q *blobdb.Queries, tx tenancy.Tx) error {
		org := scope.Organization().ID()
		r, gerr := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: org, ID: id})
		if gerr != nil {
			return notFound(gerr)
		}
		if r.StoreKey != sess.StoreKey {
			return errAnotherSession()
		}
		if r.State != SessionOpen || !r.ExpiresAt.After(s.now()) {
			return fmt.Errorf("%w: it is %s", ErrSessionClosed, r.State)
		}
		rows, err := q.SetPartETag(ctx, blobdb.SetPartETagParams{OrgID: org, SessionID: id, StoreKey: sess.StoreKey, PartNumber: clamp32(p.Number), Checksum: digest, Etag: p.ETag})
		if err != nil {
			return err
		}
		if rows == 0 {
			return fmt.Errorf("%w: part %d has no claim for this digest", ErrInvalid, p.Number)
		}
		return s.record(ctx, tx, scope, event{kind: KindPartRecorded, object: id, blobKind: r.KindName, store: r.Store, size: p.Size, part: p.Number})
	})
}

// ConfirmPart records that a part uploaded straight to the store (by a URL from IssueUpload) has arrived: the store is asked
// what it holds, and the part is accepted only if it holds the size the layout fixes and the SHA-256 the part was claimed with.
// A store that does not report the digest of a part cannot confirm one (ErrIncomplete).
func (s *Service) ConfirmPart(ctx context.Context, scope tenancy.Scope, id uuid.UUID, n int) (PartInfo, error) {
	row, spec, lay, err := s.openSession(ctx, scope, id)
	if err != nil {
		return PartInfo{}, err
	}
	if err = checkPartNumber(lay, n); err != nil {
		return PartInfo{}, err
	}
	var asked blobdb.GetPartRow
	err = s.tx(ctx, scope, true, func(ctx context.Context, q *blobdb.Queries, _ tenancy.Tx) error {
		var gerr error
		asked, gerr = q.GetPart(ctx, blobdb.GetPartParams{OrgID: scope.Organization().ID(), SessionID: id, PartNumber: clamp32(n)})
		return notFound(gerr)
	})
	if err != nil {
		return PartInfo{}, fmt.Errorf("no URL was issued for part %d: %w", n, err)
	}
	digest := hex.EncodeToString(asked.Checksum)
	etag, err := s.stored(ctx, row, spec, lay, n, digest)
	if err != nil {
		return PartInfo{}, err
	}
	info := PartInfo{Number: n, Size: lay.partStored(n), Checksum: digest, ETag: etag}
	if row.SealMode == sealNone {
		if err = s.noteContentDigest(ctx, scope, row, lay, digest); err != nil {
			return PartInfo{}, err
		}
	}
	return info, s.recordPart(ctx, scope, row, info)
}

// stored asks the store whether part n has arrived with the size the layout fixes and the digest it was claimed with, and
// returns its ETag.
func (s *Service) stored(ctx context.Context, row blobdb.KernelBlobSession, spec StoreSpec, lay layout, n int, digest string) (string, error) {
	if row.UploadToken == nil {
		return "", fmt.Errorf("%w: the upload has not been started at the store", ErrBusy)
	}
	parts, err := storeCall(ctx, s.cfg.StoreTimeout, func(ctx context.Context) ([]store.Part, error) {
		return spec.Store.ListParts(ctx, row.StoreKey, *row.UploadToken)
	})
	if err != nil {
		return "", fmt.Errorf("listing the parts at the store: %w", err)
	}
	for _, p := range parts {
		if p.Number != n {
			continue
		}
		switch {
		case p.Size != lay.partStored(n):
			return "", fmt.Errorf("%w: part %d has %d bytes at the store, not %d", ErrIncomplete, n, p.Size, lay.partStored(n))
		case p.SHA256 == "":
			return "", fmt.Errorf("%w: the store does not report the digest of part %d", ErrIncomplete, n)
		case p.SHA256 != digest:
			return "", fmt.Errorf("%w: part %d at the store is not the part that was declared", ErrIntegrity, n)
		}
		return p.ETag, nil
	}
	return "", fmt.Errorf("%w: part %d has not arrived at the store with %d bytes", ErrIncomplete, n, lay.partStored(n))
}

// sameSession reads the row of the session a request began in: one that has ended, or whose id a later session has, is refused.
func sameSession(ctx context.Context, q *blobdb.Queries, org uuid.UUID, sess blobdb.KernelBlobSession) (blobdb.KernelBlobSession, error) {
	r, err := q.GetSession(ctx, blobdb.GetSessionParams{OrgID: org, ID: sess.ID})
	if err != nil {
		return r, notFound(err)
	}
	if r.StoreKey != sess.StoreKey {
		return r, errAnotherSession()
	}
	return r, nil
}

// errAnotherSession refuses a request that began in a session which has ended, and another was begun under its id.
func errAnotherSession() error {
	return fmt.Errorf("%w: the session it began in has ended", ErrSessionClosed)
}
