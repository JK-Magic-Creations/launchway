package blob

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"errors"
	"fmt"
)

// The key of an object and its commitment are two outputs of HKDF-SHA-256 over the key of the Organization, each with its own label
// and both with the binding of the object (Organization, object, kind) as context: no two objects share a key, the commitment says
// nothing of the key, and a key that is not the one that sealed the object does not match the commitment in the header.
const (
	labelKey    = "lw-blob/2/object-key\x00"
	labelCommit = "lw-blob/2/key-commitment\x00"
)

// objectKeys derives the cipher and the key commitment of one object from the key of its Organization.
func objectKeys(orgKey []byte, b Binding) (cipher.AEAD, [commitSize]byte, error) {
	var commit [commitSize]byte
	if len(orgKey) != KeySize {
		return nil, commit, fmt.Errorf("blob: a key of %d bytes is not one of %d", len(orgKey), KeySize)
	}
	ctx := string(b.AAD())
	key, err := hkdf.Key(sha256.New, orgKey, nil, labelKey+ctx, KeySize)
	if err != nil {
		return nil, commit, fmt.Errorf("deriving the key of the object: %w", err)
	}
	defer clear(key)
	cm, err := hkdf.Key(sha256.New, orgKey, nil, labelCommit+ctx, commitSize)
	if err != nil {
		return nil, commit, fmt.Errorf("deriving the commitment of the key: %w", err)
	}
	copy(commit[:], cm)
	blockCipher, err := aes.NewCipher(key)
	if err != nil {
		return nil, commit, fmt.Errorf("making the cipher: %w", err)
	}
	aead, err := cipher.NewGCM(blockCipher)
	if err != nil {
		return nil, commit, fmt.Errorf("making the cipher: %w", err)
	}
	return aead, commit, nil
}

// newSealer is the sealer of one object, from the key of its Organization.
func newSealer(orgKey []byte, b Binding, total int64) (*sealer, error) {
	aead, commit, err := objectKeys(orgKey, b)
	if err != nil {
		return nil, err
	}
	if aead.NonceSize() != nonceSize || aead.Overhead() != TagSize {
		return nil, errors.New("blob: the cipher is not a 12-byte-nonce, 16-byte-tag AEAD")
	}
	return &sealer{aead: aead, commit: commit, aad: b.AAD(), prefix: noncePrefix(b.Object), total: total}, nil
}
