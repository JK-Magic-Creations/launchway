package blob

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The SHA-256 of an object's plaintext is derived from the customer's content: it tells whether the content equals a file someone
// already has. It is kept sealed under the Organization's data key, for the row of the session or of the object it belongs to, and
// beside the object, when it has a content scope, as a blind index under the Organization's index key of the scope and the digest
// together, which finds the same content again within that one scope and says nothing to anyone without the key. Without a key service no digest is kept.

// The states of the digest of the plaintext of an object (content_check).
const (
	digestNone     = "none"
	digestAsserted = "asserted"
	digestVerified = "verified"
	digestMismatch = "mismatch"
)

// The columns the digest is sealed or blind-indexed in.
const (
	tableSessions = "kernel.blob_sessions"
	tableObjects  = "kernel.blob_objects"
	// tableGrowing and tableGrowingParts hold the digest a writer declares for a growing object, and the digest of each of its parts.
	tableGrowing      = "kernel.blob_growing"
	tableGrowingParts = "kernel.blob_growing_parts"
	digestSealed      = "content_digest_sealed"
	digestBlind       = "content_digest_bidx"
)

func sealedDigestColumn(table string) (crypt.Column, error) {
	return crypt.SealedColumn(table, digestSealed)
}

// sealDigest seals a digest of plaintext for the row of a table.
func (s *Service) sealDigest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, table string, row uuid.UUID, digest []byte) (crypt.Sealed, error) {
	if len(digest) != sha256.Size {
		return crypt.Sealed{}, fmt.Errorf("%w: a digest of the content is %d bytes", ErrInvalid, sha256.Size)
	}
	if s.cfg.Keys == nil {
		return crypt.Sealed{}, fmt.Errorf("%w: no digest of the content is kept without a key service", ErrNoKeys)
	}
	col, err := sealedDigestColumn(table)
	if err != nil {
		return crypt.Sealed{}, err
	}
	return s.cfg.Keys.Seal(ctx, tx, scope, col, row, digest)
}

// openDigest opens the digest sealed for the row of a table.
func (s *Service) openDigest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, table string, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	if s.cfg.Keys == nil {
		return nil, ErrNoKeys
	}
	col, err := sealedDigestColumn(table)
	if err != nil {
		return nil, err
	}
	return s.cfg.Keys.Open(ctx, tx, scope, col, row, sealed)
}

// blindValue is what the blind index of a digest is computed over: the content scope and the digest, so equal content in two
// scopes has two unrelated indexes and no index says anything across scopes.
func blindValue(contentScope uuid.UUID, digest []byte) []byte {
	return append(append(make([]byte, 0, len(contentScope)+len(digest)), contentScope[:]...), digest...)
}

// blindDigest is the blind index of a digest of plaintext in a content scope, as an object row keeps it.
func (s *Service) blindDigest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, contentScope uuid.UUID, digest []byte) ([]byte, error) {
	col, err := crypt.BlindColumn(tableObjects, digestBlind)
	if err != nil {
		return nil, err
	}
	return s.cfg.Keys.Blind(ctx, tx, scope, col, blindValue(contentScope, digest))
}

// blindCandidates are the blind indexes a lookup of a digest in a content scope matches, one for each index key the Organization
// still has.
func (s *Service) blindCandidates(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, contentScope uuid.UUID, digest []byte) ([][]byte, error) {
	if s.cfg.Keys == nil {
		return nil, ErrNoKeys
	}
	col, err := crypt.BlindColumn(tableObjects, digestBlind)
	if err != nil {
		return nil, err
	}
	return s.cfg.Keys.BlindCandidates(ctx, tx, scope, col, blindValue(contentScope, digest))
}

// sameDigest compares two digests in constant time.
func sameDigest(a, b []byte) bool {
	return len(a) == sha256.Size && subtle.ConstantTimeCompare(a, b) == 1
}

// digestState is the state of the running digest of an upload in parts: it is not a digest of anything but the bytes the row holds, and
// it is sealed like one, in the row of the growing object it belongs to.
const digestStateSealed = "digest_state_sealed"

func sealedDigestStateColumn() (crypt.Column, error) {
	return crypt.SealedColumn(tableGrowing, digestStateSealed)
}

// sealDigestState seals the state of the running digest of a growing object, bound to its table, column and row.
func (s *Service) sealDigestState(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row uuid.UUID, state []byte) (crypt.Sealed, error) {
	if s.cfg.Keys == nil {
		return crypt.Sealed{}, fmt.Errorf("%w: no digest of an upload is kept without a key service", ErrNoKeys)
	}
	col, err := sealedDigestStateColumn()
	if err != nil {
		return crypt.Sealed{}, err
	}
	return s.cfg.Keys.Seal(ctx, tx, scope, col, row, state)
}

// openDigestState opens the state sealed for the row of a growing object.
func (s *Service) openDigestState(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, row uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
	if s.cfg.Keys == nil {
		return nil, ErrNoKeys
	}
	col, err := sealedDigestStateColumn()
	if err != nil {
		return nil, err
	}
	return s.cfg.Keys.Open(ctx, tx, scope, col, row, sealed)
}
