package crypt

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// Keyring is the local KeyProvider, for development and tests and for an installation that keeps its key-encryption keys in a
// file the operator protects. Each key-encryption key is 32 random bytes held in memory; a wrapped key is an envelope sealed
// under it, bound to the context, so it is authenticated like any sealed value. It is not a key service: anyone who can read
// the file can unwrap everything, which is why production installations use a service the operator or the customer controls.
type Keyring struct {
	mu      sync.RWMutex
	keys    map[KeyRef]*[keyLen]byte
	revoked map[KeyRef]bool
}

// NewKeyring makes a keyring of the given keys. Each must be 32 bytes; the slices are copied and the caller may clear them.
func NewKeyring(keys map[KeyRef][]byte) (*Keyring, error) {
	k := &Keyring{keys: map[KeyRef]*[keyLen]byte{}, revoked: map[KeyRef]bool{}}
	for ref, v := range keys {
		if ref == "" || len(v) != keyLen || allZero(v) {
			return nil, ErrInvalid
		}
		var key [keyLen]byte
		copy(key[:], v)
		k.keys[ref] = &key
	}
	return k, nil
}

// LoadKeyring reads a keyring from a JSON file: {"keys": {"<ref>": "<64 hex characters>"}}. The file must not be readable by
// the group or by others: a key file that anyone can read is refused.
func LoadKeyring(path string) (*Keyring, error) {
	clean := filepath.Clean(path)
	info, err := os.Stat(clean)
	if err != nil {
		return nil, fmt.Errorf("%w: the keyring file cannot be read", ErrInvalid)
	}
	if info.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%w: the keyring file must be readable by its owner only", ErrInvalid)
	}
	body, err := os.ReadFile(clean)
	if err != nil {
		return nil, fmt.Errorf("%w: the keyring file cannot be read", ErrInvalid)
	}
	defer clear(body)
	var file struct {
		Keys map[string]string `json:"keys"`
	}
	if err = json.Unmarshal(body, &file); err != nil {
		return nil, fmt.Errorf("%w: the keyring file is not the expected JSON", ErrInvalid)
	}
	keys := map[KeyRef][]byte{}
	for ref, text := range file.Keys {
		raw, derr := hex.DecodeString(text)
		if derr != nil {
			return nil, fmt.Errorf("%w: a key of the keyring file is not hexadecimal", ErrInvalid)
		}
		keys[KeyRef(ref)] = raw
	}
	ring, err := NewKeyring(keys)
	for _, v := range keys {
		clear(v)
	}
	return ring, err
}

// Revoke makes every later Wrap and Unwrap under ref fail with ErrKeyRevoked, as a customer revoking a key at their own key
// service would. The key material is cleared.
func (k *Keyring) Revoke(ref KeyRef) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if key, ok := k.keys[ref]; ok {
		clear(key[:])
		delete(k.keys, ref)
	}
	k.revoked[ref] = true
}

// key returns a copy of the key, so that a Revoke at the same moment cannot clear it under the caller; the caller clears the copy.
func (k *Keyring) key(ref KeyRef) (copyOfKey [keyLen]byte, err error) {
	k.mu.RLock()
	defer k.mu.RUnlock()
	if k.revoked[ref] {
		return copyOfKey, ErrKeyRevoked
	}
	key, ok := k.keys[ref]
	if !ok {
		return copyOfKey, ErrUnknownRef
	}
	return *key, nil
}

// Wrap seals the data key under the key-encryption key ref.
func (k *Keyring) Wrap(ctx context.Context, ref KeyRef, dataKey, bound []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, ErrKeyUnavailable
	}
	key, err := k.key(ref)
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	salt, err := randomSalt()
	if err != nil {
		return nil, err
	}
	return sealBytes(&key, 1, salt, dataKey, bound)
}

// Unwrap returns the data key that Wrap sealed.
func (k *Keyring) Unwrap(ctx context.Context, ref KeyRef, wrapped, bound []byte) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, ErrKeyUnavailable
	}
	key, err := k.key(ref)
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	return openBytes(&key, wrapped, bound)
}

var _ KeyProvider = (*Keyring)(nil)

// allZero says whether every byte is zero: the value of a key that was never filled in.
func allZero(b []byte) bool {
	for _, c := range b {
		if c != 0 {
			return false
		}
	}
	return true
}
