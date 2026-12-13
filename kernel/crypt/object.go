package crypt

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The key of an object: content too large for a column (a blob) is sealed in a stream of chunks by the part that stores it, under a
// key of its own that is derived here from the Organization's data key and the object's binding, so the data key never leaves
// this package and no two objects share a key. The derivation gives two outputs with labels of their own: the key, and a
// commitment to it that the sealed object carries in its header, so bytes sealed under one key are never taken as opened under
// another (an AEAD such as AES-GCM does not commit to its key by itself).
const (
	objectKeyLabel    = "launchway/crypt/v1/object-key\x00"
	objectCommitLabel = "launchway/crypt/v1/object-commitment\x00"
	// ObjectCommitLen is the length of the commitment of an object key.
	ObjectCommitLen = 32
	// ObjectNonceLen and ObjectTagLen are the nonce and tag lengths of the cipher of an object key (AES-256-GCM).
	ObjectNonceLen = 12
	ObjectTagLen   = 16
	// RootKeyLen is the length of a root key a customer holds (DeriveObjectKey).
	RootKeyLen = keyLen
	// maxBinding is the longest binding an object key is derived for.
	maxBinding = 1024
)

// ObjectKey is the cipher of one object and the commitment to its key. It holds no key bytes a caller can read.
type ObjectKey struct {
	aead    cipher.AEAD
	commit  [ObjectCommitLen]byte
	version uint32
}

// AEAD is the cipher of the object: AES-256-GCM with a 12-byte nonce and a 16-byte tag. Every nonce is used once under it;
// the caller that seals chunks says how (a counter of chunks, for example).
func (k ObjectKey) AEAD() cipher.AEAD { return k.aead }

// Commitment is the commitment to the key: the sealed object carries it, and an object whose commitment is not the one of the key
// at hand is not opened.
func (k ObjectKey) Commitment() [ObjectCommitLen]byte { return k.commit }

// KeyVersion is the version of the Organization's data key the key was derived from (0 for a key derived from a customer's root
// key): it is stored with the object, so it can be opened after the Organization rotates.
func (k ObjectKey) KeyVersion() uint32 { return k.version }

// IsZero says the key was never made.
func (k ObjectKey) IsZero() bool { return k.aead == nil }

// ObjectKey derives the key of an object of the scope's Organization from its active data key. binding says what the object is
// (its Organization, its id, its kind, in the caller's fixed layout): a different binding gives an unrelated key. tx is used only
// when the keys are not in memory, as for Seal.
func (s *Service) ObjectKey(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, binding []byte) (ObjectKey, error) {
	org := scope.Organization().ID()
	if org == uuid.Nil || !validBinding(binding) {
		return ObjectKey{}, ErrInvalid
	}
	key, version, err := s.activeKey(ctx, tx, org, PurposeData)
	if err != nil {
		return ObjectKey{}, err
	}
	defer clear(key[:])
	return deriveObjectKey(key[:], binding, version)
}

// ObjectKeyOfVersion derives the key of an object from the data key of the version the object names. A destroyed key is
// ErrDestroyed: the object can never be opened again.
func (s *Service) ObjectKeyOfVersion(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, version uint32, binding []byte) (ObjectKey, error) {
	org := scope.Organization().ID()
	if org == uuid.Nil || version == 0 || !validBinding(binding) {
		return ObjectKey{}, ErrInvalid
	}
	key, err := s.keyOfVersion(ctx, tx, org, PurposeData, version)
	if err != nil {
		return ObjectKey{}, err
	}
	defer clear(key[:])
	return deriveObjectKey(key[:], binding, version)
}

// DeriveObjectKey derives the key of an object from a root key the customer holds (RootKeyLen bytes): what a client or a Station
// that seals on the customer's side uses, with the same derivation and commitment as the platform's own keys.
func DeriveObjectKey(root, binding []byte) (ObjectKey, error) {
	if len(root) != RootKeyLen || allZero(root) || !validBinding(binding) {
		return ObjectKey{}, ErrInvalid
	}
	return deriveObjectKey(root, binding, 0)
}

func validBinding(b []byte) bool { return len(b) > 0 && len(b) <= maxBinding }

func deriveObjectKey(root, binding []byte, version uint32) (ObjectKey, error) {
	key, err := hkdf.Key(sha256.New, root, nil, objectKeyLabel+string(binding), keyLen)
	if err != nil {
		return ObjectKey{}, ErrInvalid
	}
	defer clear(key)
	commit, err := hkdf.Key(sha256.New, root, nil, objectCommitLabel+string(binding), ObjectCommitLen)
	if err != nil {
		return ObjectKey{}, ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ObjectKey{}, ErrInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return ObjectKey{}, ErrInvalid
	}
	out := ObjectKey{aead: aead, version: version}
	copy(out.commit[:], commit)
	return out, nil
}
