package crypt

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The operations below open transactions of their own (tenancy.InOrg), so they are not called from inside one: that is
// tenancy.ErrNested. None of them calls the key service inside a transaction: each reads the keys in a short read-only
// transaction, talks to the key service with no transaction open, and then writes in a second one that checks what it read is
// still true (ErrConflict when another server changed the keys meanwhile; nothing is written then, and the call may be made
// again). Each forgets what the service holds of the Organization once it has finished.

// preparedKey is a key made and wrapped before the transaction that stores it.
type preparedKey struct {
	purpose Purpose
	version uint32
	ref     KeyRef
	wrapped []byte
}

// readKeys reads the Organization's key records in a read-only transaction.
func (s *Service) readKeys(ctx context.Context, scope tenancy.Scope, org uuid.UUID) (recs []KeyRecord, err error) {
	err = tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (e error) {
		recs, e = s.store.List(ctx, tx, org)
		return e
	})
	return recs, err
}

// Provision makes the Organization's first data key and index key, if it has none. It is safe to call again and from many
// servers at once: the second finds the keys the first made. An Organization whose keys were destroyed stays without them
// (ErrDestroyed).
func (s *Service) Provision(ctx context.Context, scope tenancy.Scope) error {
	org := scopeOrg(scope)
	if org == uuid.Nil {
		return ErrInvalid
	}
	if s.cache.isDead(org) {
		return ErrDestroyed
	}
	recs, err := s.readKeys(ctx, scope, org)
	if err != nil {
		return err
	}
	have := map[Purpose]bool{}
	for _, r := range recs {
		if r.State == StateDestroyed {
			return ErrDestroyed
		}
		have[r.Purpose] = true
	}
	var made []preparedKey
	for _, p := range []Purpose{PurposeData, PurposeIndex} {
		if have[p] {
			continue
		}
		pk, perr := s.prepare(ctx, org, p, 1)
		if perr != nil {
			return perr
		}
		made = append(made, pk)
	}
	if len(made) == 0 {
		return nil
	}
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for _, pk := range made {
			if _, err = s.store.Insert(ctx, tx, org, pk.record()); err != nil {
				return err
			}
		}
		return nil
	})
	s.cache.expire(org)
	return err
}

// Rotate makes a new version of the Organization's data key (or index key) the active one. The old version stays for reading
// what it sealed. Rotating the index key makes every blind index stale: do it only together with rebuilding them. When another
// server rotates at the same moment, one of the two gets ErrConflict.
func (s *Service) Rotate(ctx context.Context, scope tenancy.Scope, p Purpose) error {
	org := scopeOrg(scope)
	if org == uuid.Nil || (p != PurposeData && p != PurposeIndex) {
		return ErrInvalid
	}
	if s.cache.isDead(org) {
		return ErrDestroyed
	}
	recs, err := s.readKeys(ctx, scope, org)
	if err != nil {
		return err
	}
	newest, err := newestVersion(recs, p)
	if err != nil {
		return err
	}
	pk, err := s.prepare(ctx, org, p, newest+1)
	if err != nil {
		return err
	}
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		now, lerr := s.store.List(ctx, tx, org)
		if lerr != nil {
			return lerr
		}
		if current, nerr := newestVersion(now, p); nerr != nil || current != newest {
			return orConflict(nerr)
		}
		if lerr = s.store.Retire(ctx, tx, org, p); lerr != nil {
			return lerr
		}
		made, ierr := s.store.Insert(ctx, tx, org, pk.record())
		if ierr != nil {
			return ierr
		}
		if !made {
			return ErrConflict
		}
		return nil
	})
	s.cache.expire(org)
	return err
}

// newestVersion is the highest version of the purpose; it refuses an Organization whose keys were destroyed, one that has none,
// and one that holds as many records as there may be.
func newestVersion(recs []KeyRecord, p Purpose) (uint32, error) {
	var newest uint32
	for _, r := range recs {
		if r.State == StateDestroyed {
			return 0, ErrDestroyed
		}
		if r.Purpose == p {
			newest = max(newest, r.Version)
		}
	}
	if newest == 0 {
		return 0, ErrNoKey
	}
	if len(recs) >= MaxKeys {
		return 0, ErrInvalid
	}
	return newest, nil
}

// orConflict is the error of a check made in the writing transaction: what it found, or ErrConflict when it found nothing wrong
// but the keys are not what the call read.
func orConflict(err error) error {
	if err != nil {
		return err
	}
	return ErrConflict
}

func (k preparedKey) record() KeyRecord {
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	return KeyRecord{ID: id, Purpose: k.purpose, Version: k.version, State: StateActive, Ref: k.ref, Wrapped: NewWrapped(k.wrapped)}
}

// prepare generates a key and wraps it under the reference the policy names for the Organization, with no transaction open.
func (s *Service) prepare(ctx context.Context, org uuid.UUID, p Purpose, version uint32) (preparedKey, error) {
	ref, err := s.refs.RefFor(ctx, org)
	if err != nil {
		return preparedKey{}, providerError(err)
	}
	key, err := newDataKey()
	if err != nil {
		return preparedKey{}, err
	}
	defer clear(key[:])
	wrapped, err := s.providerWrap(ctx, ref, key[:], wrapContext(org, string(p), version))
	if err != nil {
		return preparedKey{}, err
	}
	s.log.LogAttrs(ctx, slog.LevelInfo, "crypt: key made", slog.String("org", org.String()), slog.String("purpose", string(p)), slog.Uint64("version", uint64(version)), slog.String("ref", string(ref)))
	return preparedKey{purpose: p, version: version, ref: ref, wrapped: wrapped}, nil
}

// Rewrap wraps every key of the Organization again under the reference the policy now names, and returns how many it changed. It
// is what an operator runs for each Organization (a page of them at a time, from a job) after the key-encryption key was
// replaced: the data keys themselves, and so every sealed value, stay as they are. The old reference must still unwrap while
// it runs. A key already under the right reference is left alone, so the run can be repeated and resumed.
func (s *Service) Rewrap(ctx context.Context, scope tenancy.Scope) (int, error) {
	return s.RewrapThrough(ctx, scope, func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, fn)
	})
}

// RewrapThrough is Rewrap with the transaction that stores the keys given by the caller: the host's command passes one that may
// write while the Organization is suspended, whose keys must move as every other's do.
func (s *Service) RewrapThrough(ctx context.Context, scope tenancy.Scope, write GlobalDoor) (int, error) {
	org := scopeOrg(scope)
	if org == uuid.Nil {
		return 0, ErrInvalid
	}
	ref, err := s.refs.RefFor(ctx, org)
	if err != nil {
		return 0, providerError(err)
	}
	recs, err := s.readKeys(ctx, scope, org)
	if err != nil {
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
		w, werr := s.rewrapOne(ctx, org, r, ref)
		if werr != nil {
			return 0, werr
		}
		todo = append(todo, moved{r, w})
	}
	if len(todo) == 0 {
		return 0, nil
	}
	err = write(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		for _, m := range todo {
			if err = s.store.Rewrap(ctx, tx, org, m.rec.ID, ref, NewWrapped(m.wrapped)); err != nil {
				return err
			}
		}
		return nil
	})
	s.cache.expire(org)
	if err != nil {
		return 0, err
	}
	return len(todo), nil
}

// rewrapOne unwraps one key under its old reference and wraps it under the new one, with no transaction open.
func (s *Service) rewrapOne(ctx context.Context, org uuid.UUID, r KeyRecord, ref KeyRef) ([]byte, error) {
	bound := wrapContext(org, string(r.Purpose), r.Version)
	raw, err := s.providerUnwrap(ctx, r.Ref, r.Wrapped.b, bound)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	wrapped, err := s.providerWrap(ctx, ref, raw, bound)
	if err != nil {
		return nil, err
	}
	s.log.LogAttrs(ctx, slog.LevelInfo, "crypt: key rewrapped", slog.String("org", org.String()), slog.String("purpose", string(r.Purpose)), slog.Uint64("version", uint64(r.Version)), slog.String("from", string(r.Ref)), slog.String("to", string(ref)))
	return wrapped, nil
}

// Shred destroys the Organization's keys: the wrapped bytes are removed from the store and what the Organization sealed can never
// be read again. This process refuses the Organization for good (ErrDestroyed), even to a transaction that began before the shred
// and still sees the keys. Another server begins no Seal or Open with the keys later than CacheTTL after the shred commits: its
// copy of the keys ends by then, and it reads them again only at READ COMMITTED, where the destroyed rows are seen. A value it
// seals in that time can never be opened. When the Organization is being deleted the door serves no transaction for it on any
// server, and the key participant erases before every other. A copy of the table kept in a backup can still be unwrapped for as long as the key-encryption key lives:
// shredding is complete when the backups of the keys have expired, or the reference is revoked.
func (s *Service) Shred(ctx context.Context, scope tenancy.Scope) error {
	org := scopeOrg(scope)
	if org == uuid.Nil {
		return ErrInvalid
	}
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return s.store.Destroy(ctx, tx, org)
	})
	if err != nil {
		return err
	}
	s.cache.bury(org)
	s.log.LogAttrs(ctx, slog.LevelWarn, "crypt: keys destroyed", slog.String("org", org.String()))
	return nil
}
