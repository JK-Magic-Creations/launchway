package keyring

import "context"

// KeyStore is where the keyring keeps the keys that belong to an Organization: its data keys and, for every
// Organization but the default one, its key-encryption keys (stage S4 of the wall, docs/development/the-wall.md).
// The engine's implementation lives in internal/store, takes a Scope for each Organization and puts the wall's
// row-level security between them; the keyring only names the Organization with the org slot of a Binding, which is ""
// for the default Organization and the Organization's id for any other.
//
// The installation's own key-encryption keys (encryption_keks) and its small facts (encryption_state) are the
// installation's, not an Organization's, and stay with the DB of Open.
type KeyStore interface {
	// DEK returns a data key as stored (wrapped, never the key).
	DEK(ctx context.Context, org, purpose string, version uint32) (DEKRecord, bool, error)
	// NewestDEK returns the newest data key version of a purpose, false if there is none.
	NewestDEK(ctx context.Context, org, purpose string) (uint32, bool, error)
	// PutDEK stores a data key; if that version exists already, the stored one stands.
	PutDEK(ctx context.Context, r DEKRecord) error
	// DEKs lists every data key of every Organization, whatever its status (never their values): the operator's view.
	DEKs(ctx context.Context) ([]DEKRecord, error)
	// RewrapDEK replaces the wrapping of a data key, if it still has the key-encryption key r names.
	RewrapDEK(ctx context.Context, r DEKRecord, kek uint32, wrapped string) (bool, error)
	// CountDEKsUnder counts the data keys of an Organization wrapped by a key-encryption key version.
	CountDEKsUnder(ctx context.Context, org string, kek uint32) (int, error)
	// DeleteDEKsUnder removes them (the discard of an orphaned key-encryption key).
	DeleteDEKsUnder(ctx context.Context, org string, kek uint32) error

	// BaseKEKs lists an Organization's key-encryption keys, oldest first.
	BaseKEKs(ctx context.Context, org string) ([]BaseKEKRecord, error)
	// PutBaseKEK stores a key-encryption key; if that version exists already, the stored one stands.
	PutBaseKEK(ctx context.Context, r BaseKEKRecord) error
	// SetBaseKEKWrap replaces how a key-encryption key is wrapped, if it still has the wrapping that was read.
	SetBaseKEKWrap(ctx context.Context, org string, version uint32, holder, wrapped, old string) (bool, error)
	// RetireBaseKEK marks a key-encryption key retired.
	RetireBaseKEK(ctx context.Context, org string, version uint32, at int64) error
	// BasesWithKeys lists the Organizations (other than the default one) that have key-encryption keys, whatever their status.
	BasesWithKeys(ctx context.Context) ([]string, error)
	// DeleteBaseKEK removes one of an Organization's key-encryption keys (the discard of an orphan).
	DeleteBaseKEK(ctx context.Context, org string, version uint32) error
	// ShredBase deletes an Organization's key-encryption keys and data keys from the database; the Organization must
	// be suspended. It defeats reading what was sealed for it from the database as it is now, and from any copy of the
	// database made after the shred. It does NOT defeat a copy made before the shred used together with the root key:
	// the Organization's key-encryption key is wrapped only by the root key, which the operator holds. True
	// crypto-shredding needs part of the Organization's key to be held outside the database (a key the customer holds)
	// and is not built yet.
	ShredBase(ctx context.Context, org string) (deks, keks int, err error)
}

// DEKRecord is a data key as stored: wrapped by a key-encryption key.
type DEKRecord struct {
	Org, Purpose string
	Version      uint32
	KEKVersion   uint32
	Wrapped      string
	CreatedAt    int64
}

// BaseKEKRecord is an Organization's key-encryption key as stored: wrapped by the installation's root key.
type BaseKEKRecord struct {
	Org       string
	Version   uint32
	Holder    string
	Wrapped   string
	CreatedAt int64
	Retired   int64
}
