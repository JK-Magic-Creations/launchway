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
	out := make([]crypt.KeyRecord, 0, len(rows))
	for _, r := range rows {
		if r.Version < 1 {
			return nil, crypt.ErrMalformed
		}
		out = append(out, crypt.KeyRecord{ID: r.ID, Purpose: crypt.Purpose(r.Purpose), Version: uint32(r.Version), State: crypt.KeyState(r.State), Ref: crypt.KeyRef(r.KekRef), Wrapped: r.KeyWrapped})
	}
	return out, nil
}

// Insert adds an active key, and says whether it was added.
func (Store) Insert(ctx context.Context, tx tenancy.Tx, org uuid.UUID, rec crypt.KeyRecord) (bool, error) {
	n, err := keysdb.New(tx).InsertKey(ctx, keysdb.InsertKeyParams{OrgID: org, ID: rec.ID, Purpose: string(rec.Purpose), Version: int32(rec.Version), KekRef: string(rec.Ref), KeyWrapped: rec.Wrapped})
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
