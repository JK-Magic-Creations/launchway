// Package keystore is the crypt.KeyStore that keeps wrapped keys in the table kernel.org_keys. Every method runs in a transaction
// bound to one Organization, and every statement names it.
package keystore

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore/internal/keysdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Store is the KeyStore of the database.
type Store struct{}

// New makes the store. It holds no state: the transaction is the caller's.
func New() Store { return Store{} }

var _ crypt.KeyStore = Store{}

// List returns every key of the Organization (at most crypt.MaxKeys).
func (Store) List(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]crypt.KeyRecord, error) {
	rows, err := keysdb.New(tx).ListKeys(ctx, org)
	if err != nil {
		return nil, fmt.Errorf("crypt: read the keys: %w", err)
	}
	if len(rows) > crypt.MaxKeys {
		return nil, crypt.ErrTooManyKeys
	}
	out := make([]crypt.KeyRecord, 0, len(rows))
	for _, r := range rows {
		if r.Version < 1 {
			return nil, crypt.ErrMalformed
		}
		out = append(out, crypt.KeyRecord{ID: r.ID, Purpose: crypt.Purpose(r.Purpose), Version: r.Version, State: crypt.KeyState(r.State), Ref: crypt.KeyRef(r.KekRef), Wrapped: r.KeyWrapped})
	}
	return out, nil
}

// Insert adds an active key, and says whether it was added.
func (Store) Insert(ctx context.Context, tx tenancy.Tx, org uuid.UUID, rec crypt.KeyRecord) (bool, error) {
	n, err := keysdb.New(tx).InsertKey(ctx, keysdb.InsertKeyParams{OrgID: org, ID: rec.ID, Purpose: string(rec.Purpose), Version: rec.Version, KekRef: string(rec.Ref), KeyWrapped: rec.Wrapped})
	if err != nil {
		return false, fmt.Errorf("crypt: store a key: %w", err)
	}
	return n == 1, nil
}

// Retire makes the active key of the purpose retired.
func (Store) Retire(ctx context.Context, tx tenancy.Tx, org uuid.UUID, purpose crypt.Purpose) error {
	if _, err := keysdb.New(tx).RetireKey(ctx, keysdb.RetireKeyParams{OrgID: org, Purpose: string(purpose)}); err != nil {
		return fmt.Errorf("crypt: retire a key: %w", err)
	}
	return nil
}

// Rewrap replaces the wrapped bytes and the reference of one key.
func (Store) Rewrap(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, ref crypt.KeyRef, wrapped crypt.Wrapped) error {
	n, err := keysdb.New(tx).RewrapKey(ctx, keysdb.RewrapKeyParams{OrgID: org, ID: id, KekRef: string(ref), KeyWrapped: wrapped})
	if err != nil {
		return fmt.Errorf("crypt: rewrap a key: %w", err)
	}
	if n != 1 {
		return crypt.ErrNoKey
	}
	return nil
}

// Destroy removes the wrapped bytes of every key of the Organization.
func (Store) Destroy(ctx context.Context, tx tenancy.Tx, org uuid.UUID) error {
	if _, err := keysdb.New(tx).DestroyKeys(ctx, org); err != nil {
		return fmt.Errorf("crypt: destroy the keys: %w", err)
	}
	return nil
}

// Directory is the store of the directory's keys, which belong to no Organization: the peer key in kernel.peer_keys and every
// other in kernel.directory_keys. Its
// methods run in the transaction the identity part's door opens.
type Directory struct{}

// NewDirectory makes the store of the directory's keys. It holds no state: the transaction is the caller's.
func NewDirectory() Directory { return Directory{} }

var _ crypt.DirectoryKeyStore = Directory{}

// List returns every key of the directory (at most crypt.MaxKeys).
func (Directory) List(ctx context.Context, tx tenancy.Tx) ([]crypt.KeyRecord, error) {
	rows, err := keysdb.New(tx).ListDirectoryKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("crypt: read the keys of the directory: %w", err)
	}
	if len(rows) > crypt.MaxKeys {
		return nil, crypt.ErrTooManyKeys
	}
	out := make([]crypt.KeyRecord, 0, len(rows))
	for _, r := range rows {
		if r.Version < 1 {
			return nil, crypt.ErrMalformed
		}
		out = append(out, crypt.KeyRecord{ID: r.ID, Purpose: crypt.Purpose(r.Purpose), Version: r.Version, State: crypt.KeyState(r.State), Ref: crypt.KeyRef(r.KekRef), Wrapped: r.KeyWrapped})
	}
	peers, err := keysdb.New(tx).ListPeerKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("crypt: read the peer keys: %w", err)
	}
	if len(peers) > crypt.MaxKeys {
		return nil, crypt.ErrTooManyKeys
	}
	for _, r := range peers {
		if r.Version < 1 {
			return nil, crypt.ErrMalformed
		}
		out = append(out, crypt.KeyRecord{ID: r.ID, Purpose: crypt.PurposePeer, Version: r.Version, State: crypt.KeyState(r.State), Ref: crypt.KeyRef(r.KekRef), Wrapped: r.KeyWrapped})
	}
	return out, nil
}

// Retire retires the active key of the purpose.
func (Directory) Retire(ctx context.Context, tx tenancy.Tx, p crypt.Purpose) error {
	var err error
	if p == crypt.PurposePeer {
		err = keysdb.New(tx).RetirePeerKey(ctx)
	} else {
		err = keysdb.New(tx).RetireDirectoryKey(ctx, string(p))
	}
	if err != nil {
		return fmt.Errorf("crypt: retire a key of the directory: %w", err)
	}
	return nil
}

// Rewrap replaces the wrapped bytes and the reference of one key of the directory.
func (Directory) Rewrap(ctx context.Context, tx tenancy.Tx, p crypt.Purpose, id uuid.UUID, ref crypt.KeyRef, wrapped crypt.Wrapped) error {
	var n int64
	var err error
	if p == crypt.PurposePeer {
		n, err = keysdb.New(tx).RewrapPeerKey(ctx, keysdb.RewrapPeerKeyParams{ID: id, KekRef: string(ref), KeyWrapped: wrapped})
	} else {
		n, err = keysdb.New(tx).RewrapDirectoryKey(ctx, keysdb.RewrapDirectoryKeyParams{ID: id, KekRef: string(ref), KeyWrapped: wrapped})
	}
	if err == nil && n != 1 {
		err = crypt.ErrNoKey
	}
	if err != nil {
		return fmt.Errorf("crypt: rewrap a key of the directory: %w", err)
	}
	return nil
}

// Insert adds an active key of the directory, and says whether it was added.
func (Directory) Insert(ctx context.Context, tx tenancy.Tx, rec crypt.KeyRecord) (bool, error) {
	var n int64
	var err error
	if rec.Purpose == crypt.PurposePeer {
		n, err = keysdb.New(tx).InsertPeerKey(ctx, keysdb.InsertPeerKeyParams{ID: rec.ID, Version: rec.Version, KekRef: string(rec.Ref), KeyWrapped: rec.Wrapped})
	} else {
		n, err = keysdb.New(tx).InsertDirectoryKey(ctx, keysdb.InsertDirectoryKeyParams{ID: rec.ID, Purpose: string(rec.Purpose), Version: rec.Version, KekRef: string(rec.Ref), KeyWrapped: rec.Wrapped})
	}
	if err != nil {
		return false, fmt.Errorf("crypt: store a key of the directory: %w", err)
	}
	return n == 1, nil
}
