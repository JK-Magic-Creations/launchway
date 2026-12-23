package crypt

import (
	"context"
	"crypto/hkdf"
	"crypto/sha256"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// DirectoryID is the id a value of the directory is bound to in place of an Organization's: the maximum uuid, which no
// Organization has (their ids are made as version 7). The directory is what belongs to the installation and to no Organization:
// the identity part's operators, their sessions and the codes the host issues. Its keys are kept apart (kernel.directory_keys, the peer key in kernel.peer_keys),
// made, wrapped and opened with the same envelope, provider and reference policy as an Organization's, and a value sealed for the
// directory opens for no Organization, nor the other way round (the id is part of what the envelope is bound to).
func DirectoryID() uuid.UUID { return uuid.Max }

// scopeOrg is the id of the scope's Organization, and the nil id for the directory's: a scope can never name the directory.
func scopeOrg(scope tenancy.Scope) uuid.UUID {
	id := scope.Organization().ID()
	if id == DirectoryID() {
		return uuid.Nil
	}
	return id
}

// DirectoryKeyStore keeps the wrapped keys of the directory, which belong to the installation.
// Its methods run in a transaction bound to no Organization, which only the identity part's door opens.
type DirectoryKeyStore interface {
	// List returns every key of the directory, at most MaxKeys, by purpose and version.
	List(ctx context.Context, tx tenancy.Tx) ([]KeyRecord, error)
	// Insert adds a key as the active one of its purpose and version, and says whether it did: false means another caller made
	// that version first.
	Insert(ctx context.Context, tx tenancy.Tx, rec KeyRecord) (bool, error)
	// Retire makes the active key of the purpose a retired one, if there is one.
	Retire(ctx context.Context, tx tenancy.Tx, p Purpose) error
	// Rewrap replaces the wrapped bytes and the reference of one key.
	Rewrap(ctx context.Context, tx tenancy.Tx, p Purpose, id uuid.UUID, ref KeyRef, wrapped Wrapped) error
}

// GlobalDoor runs fn in a transaction bound to no Organization; the identity part hands one to ProvisionDirectory, since this part
// opens no such transaction itself.
type GlobalDoor func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error

// ProvisionDirectory makes the directory's data key, if it has none. It is safe to call again and from many servers at once. It
// reads in one transaction (read), wraps the new key with no transaction open, and stores it in a second (write).
func (s *Service) ProvisionDirectory(ctx context.Context, read, write GlobalDoor) error {
	return s.provisionDirectory(ctx, PurposeData, read, write)
}

// ProvisionPeerKey is ProvisionDirectory for the installation's peer key (PurposePeer).
func (s *Service) ProvisionPeerKey(ctx context.Context, read, write GlobalDoor) error {
	return s.provisionDirectory(ctx, PurposePeer, read, write)
}

func (s *Service) provisionDirectory(ctx context.Context, p Purpose, read, write GlobalDoor) error {
	if s.dir == nil {
		return ErrNotConfigured
	}
	var recs []KeyRecord
	if err := read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		recs, err = s.dir.List(ctx, tx)
		return err
	}); err != nil {
		return err
	}
	for _, r := range recs {
		if r.Purpose == p {
			// Another server may have made it since this one read the keys into memory.
			s.cache.expire(DirectoryID())
			return nil
		}
	}
	pk, err := s.prepare(ctx, DirectoryID(), p, 1)
	if err != nil {
		return err
	}
	err = write(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, ierr := s.dir.Insert(ctx, tx, pk.record())
		return ierr
	})
	s.cache.expire(DirectoryID())
	return err
}

// RotatePeerKey makes the next version of the installation's peer key and retires the current one, and returns the new version (1 if
// there was no key). Servers read the key when they start, so a rotation takes effect on each at its next start; they go on accepting
// the version before the newest, so a secret that was taken is refused everywhere only after two rotations, each followed by a restart. A server
// that has not restarted since the rotation before holds neither of the two newest after another one, so a key that was rotated
// before is rotated again only when restarted says every server has started since (ErrRestartFirst).
func (s *Service) RotatePeerKey(ctx context.Context, read, write GlobalDoor, restarted bool) (uint32, error) {
	if s.dir == nil {
		return 0, ErrNotConfigured
	}
	var recs []KeyRecord
	if err := read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		recs, err = s.dir.List(ctx, tx)
		return err
	}); err != nil {
		return 0, err
	}
	if len(recs) >= MaxKeys {
		return 0, ErrTooLarge
	}
	var newest uint32
	for _, r := range recs {
		if r.Purpose == PurposePeer {
			newest = max(newest, r.Version)
		}
	}
	if newest > 1 && !restarted {
		return 0, ErrRestartFirst
	}
	pk, err := s.prepare(ctx, DirectoryID(), PurposePeer, newest+1)
	if err != nil {
		return 0, err
	}
	err = write(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		if rerr := s.dir.Retire(ctx, tx, PurposePeer); rerr != nil {
			return rerr
		}
		made, ierr := s.dir.Insert(ctx, tx, pk.record())
		if ierr == nil && !made {
			return ErrConflict
		}
		return ierr
	})
	s.cache.expire(DirectoryID())
	if err != nil {
		return 0, err
	}
	return newest + 1, nil
}

// MovingDoor is a GlobalDoor that is told how many keys its function moves.
type MovingDoor func(ctx context.Context, moving int, fn func(ctx context.Context, tx tenancy.Tx) error) error

// RewrapDirectory wraps every key of the directory, the peer keys among them, under the reference the policy now names, and returns
// how many it changed: Rewrap for what belongs to no Organization. The old reference must still unwrap while it runs, and a key
// already under the right reference is left alone, so the run can be repeated.
func (s *Service) RewrapDirectory(ctx context.Context, read GlobalDoor, write MovingDoor) (int, error) {
	if s.dir == nil {
		return 0, ErrNotConfigured
	}
	ref, err := s.refs.RefFor(ctx, DirectoryID())
	if err != nil {
		return 0, providerError(err)
	}
	var recs []KeyRecord
	if err = read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		recs, err = s.dir.List(ctx, tx)
		return err
	}); err != nil {
		return 0, err
	}
	type moved struct {
		rec     KeyRecord
		wrapped []byte
	}
	var todo []moved
	for _, r := range recs {
		if r.State == StateDestroyed || r.Ref == ref {
			continue
		}
		w, werr := s.rewrapOne(ctx, DirectoryID(), r, ref)
		if werr != nil {
			return 0, werr
		}
		todo = append(todo, moved{r, w})
	}
	// The door is opened even with nothing to move, so that every run is in the installation's trail.
	err = write(ctx, len(todo), func(ctx context.Context, tx tenancy.Tx) error {
		for _, m := range todo {
			if werr := s.dir.Rewrap(ctx, tx, m.rec.Purpose, m.rec.ID, ref, NewWrapped(m.wrapped)); werr != nil {
				return werr
			}
		}
		return nil
	})
	s.cache.expire(DirectoryID())
	if err != nil {
		return 0, err
	}
	return len(todo), nil
}

// Derived is a secret made from one version of the installation's peer key (DirectoryDerived).
type Derived struct {
	Version uint32
	Secret  [32]byte
}

// DirectoryDerived gives one secret for label from each of the two newest versions of the installation's peer key, newest first:
// the current one, which a caller uses, and the one before it, which it still accepts while the servers change over. The key itself
// is never given out, and no other purpose's key can be asked for: a secret made from the key that seals values would be a second
// use of it.
func (s *Service) DirectoryDerived(ctx context.Context, tx tenancy.Tx, label string) ([]Derived, error) {
	if s.dir == nil {
		return nil, ErrNotConfigured
	}
	if label == "" {
		return nil, ErrInvalid
	}
	e, err := s.entry(ctx, tx, DirectoryID())
	if err != nil {
		return nil, err
	}
	var out []Derived
	for v := e.active[PurposePeer]; v >= 1 && len(out) < 2; v-- {
		key, kerr := s.keyOfVersion(ctx, tx, DirectoryID(), PurposePeer, v)
		if kerr != nil {
			return nil, kerr
		}
		derived, derr := hkdf.Key(sha256.New, key[:], nil, "launchway/crypt/v1/derived\x00"+label, len(Derived{}.Secret))
		clear(key[:])
		if derr != nil {
			return nil, derr
		}
		out = append(out, Derived{Version: v, Secret: [32]byte(derived)})
		clear(derived)
	}
	if len(out) == 0 {
		return nil, ErrNoKey
	}
	return out, nil
}

// SealDirectory seals plaintext for one column of one row of a table of the directory, under the directory's active data key. tx
// is the transaction the caller is in, used only when the keys are not in memory.
func (s *Service) SealDirectory(ctx context.Context, tx tenancy.Tx, col Column, row uuid.UUID, plaintext []byte) (Sealed, error) {
	b := Binding{Org: DirectoryID(), Column: col, Row: row}
	if s.dir == nil {
		return Sealed{}, ErrNotConfigured
	}
	if !b.valid() || !strings.HasSuffix(col.name, "_sealed") {
		return Sealed{}, ErrInvalid
	}
	if len(plaintext) > MaxPlaintext {
		return Sealed{}, ErrTooLarge
	}
	key, version, err := s.activeKey(ctx, tx, DirectoryID(), PurposeData)
	if err != nil {
		return Sealed{}, err
	}
	defer clear(key[:])
	salt, err := randomSalt()
	if err != nil {
		return Sealed{}, err
	}
	env, err := sealBytes(&key, version, salt, plaintext, b.associatedData())
	if err != nil {
		return Sealed{}, err
	}
	return Sealed{b: env}, nil
}

// OpenDirectory returns the plaintext of a value sealed for the directory, this column and this row. A value made for another
// column, row or Organization does not open: ErrCannotOpen. The key service being unreachable is ErrKeyUnavailable: nothing is
// opened without it.
func (s *Service) OpenDirectory(ctx context.Context, tx tenancy.Tx, col Column, row uuid.UUID, sealed Sealed) ([]byte, error) {
	b := Binding{Org: DirectoryID(), Column: col, Row: row}
	if s.dir == nil {
		return nil, ErrNotConfigured
	}
	if !b.valid() || !strings.HasSuffix(col.name, "_sealed") || sealed.IsZero() {
		return nil, ErrInvalid
	}
	key, err := s.keyOfVersion(ctx, tx, DirectoryID(), PurposeData, sealed.KeyVersion())
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	return openBytes(&key, sealed.b, b.associatedData())
}
