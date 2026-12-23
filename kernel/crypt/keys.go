package crypt

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Purpose is what a key of an Organization is for.
type Purpose string

// The purposes of an Organization's keys.
const (
	// PurposeData keys seal values (Service.Seal).
	PurposeData Purpose = "data"
	// PurposeIndex keys compute blind indexes (Service.Blind). A blind index is kept for as long as its key is the same, so this
	// key is rotated only together with a rebuild of the indexes it made.
	PurposeIndex Purpose = "index"
	// PurposePeer is a key of the installation only (never of an Organization): the servers of a cell derive from it what they prove
	// to one another who they are with (Service.DirectoryDerived). It seals nothing, and nothing else is derived from it.
	PurposePeer Purpose = "peer"
)

// KeyState is where a stored key is in its life.
type KeyState string

// The states of a stored key. A key is active until the next version replaces it, and is then retired: it still opens what it
// sealed and seals nothing new. A destroyed key has no bytes any more.
const (
	StateActive    KeyState = "active"
	StateRetired   KeyState = "retired"
	StateDestroyed KeyState = "destroyed"
)

// Wrapped is a data key as the key service wrapped it: opaque bytes that only the provider can open. It is the type of every
// column named *_wrapped, so those columns hold nothing else. The zero value is NULL.
type Wrapped struct{ b []byte }

// NewWrapped holds the bytes a provider returned.
func NewWrapped(b []byte) Wrapped { return Wrapped{b: append([]byte(nil), b...)} }

// BytesValue is how the database driver reads the value to write it.
func (w Wrapped) BytesValue() ([]byte, error) { return w.b, nil }

// ScanBytes is how the database driver hands the value read.
func (w *Wrapped) ScanBytes(v []byte) error {
	if v == nil {
		*w = Wrapped{}
		return nil
	}
	*w = NewWrapped(v)
	return nil
}

// Bytes is a copy of the wrapped key.
func (w Wrapped) Bytes() []byte { return append([]byte(nil), w.b...) }

// IsZero says the value is NULL.
func (w Wrapped) IsZero() bool { return w.b == nil }

// String never shows the bytes.
func (Wrapped) String() string { return "wrapped-key" }

// GoString never shows the bytes either.
func (w Wrapped) GoString() string { return w.String() }

// KeyRecord is one stored key of an Organization.
type KeyRecord struct {
	ID      uuid.UUID
	Purpose Purpose
	Version uint32
	State   KeyState
	Ref     KeyRef
	Wrapped Wrapped
}

// KeyStore keeps the wrapped keys of Organizations in the table kernel.org_keys, which is behind the wall: every method runs in
// a transaction bound to the Organization, so no call can read or write another's keys. Package keystore is the one
// implementation.
type KeyStore interface {
	// List returns every key of the Organization, at most MaxKeys, by purpose and version.
	List(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]KeyRecord, error)
	// Insert adds a key as the active one of its purpose and version, and says whether it did: false means another caller made
	// that version first.
	Insert(ctx context.Context, tx tenancy.Tx, org uuid.UUID, rec KeyRecord) (bool, error)
	// Retire makes the active key of the purpose retired.
	Retire(ctx context.Context, tx tenancy.Tx, org uuid.UUID, purpose Purpose) error
	// Rewrap replaces the wrapped bytes and the reference of one key.
	Rewrap(ctx context.Context, tx tenancy.Tx, org uuid.UUID, id uuid.UUID, ref KeyRef, wrapped Wrapped) error
	// Destroy removes the wrapped bytes of every key of the Organization and marks the keys destroyed.
	Destroy(ctx context.Context, tx tenancy.Tx, org uuid.UUID) error
}

// MaxKeys bounds how many key records an Organization may have (versions of both purposes): List never returns more, and a
// rotation that would pass it is refused. A million Organizations at this bound are still one indexed read each.
const MaxKeys = 200

// RefPolicy says which key-encryption key wraps the next key of an Organization. The default is one reference for the whole
// installation; an installation where customers hold their own keys gives each of them a reference of its own here, and the
// provider reaches the customer's key service with it.
type RefPolicy interface {
	RefFor(ctx context.Context, org uuid.UUID) (KeyRef, error)
}

// FixedRef is the RefPolicy that names the same key-encryption key for every Organization.
func FixedRef(ref KeyRef) RefPolicy { return fixedRef(ref) }

type fixedRef KeyRef

func (f fixedRef) RefFor(context.Context, uuid.UUID) (KeyRef, error) { return KeyRef(f), nil }
