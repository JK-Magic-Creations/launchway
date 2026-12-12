package crypt

import (
	"context"
	"log/slog"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The operations below open a transaction of their own (tenancy.InOrg), so they are not called from inside one: that is
// tenancy.ErrNested. Each forgets what the service holds of the Organization once the transaction has committed.

// Provision makes the Organization's first data key and index key, if it has none. It is safe to call again and from many
// servers at once: the second finds the keys the first made. An Organization whose keys were destroyed stays without them
// (ErrDestroyed).
func (s *Service) Provision(ctx context.Context, scope tenancy.Scope) error {
	org := scope.Organization().ID()
	if org == uuid.Nil {
		return ErrInvalid
	}
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		recs, err := s.store.List(ctx, tx, org)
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
		for _, p := range []Purpose{PurposeData, PurposeIndex} {
			if !have[p] {
				if _, err = s.addVersion(ctx, tx, org, p, 1); err != nil {
					return err
				}
			}
		}
		return nil
	})
	s.cache.drop(org)
	return err
}

// Rotate makes a new version of the Organization's data key (or index key) the active one. The old version stays for reading
// what it sealed. Rotating the index key makes every blind index stale: do it only together with rebuilding them.
func (s *Service) Rotate(ctx context.Context, scope tenancy.Scope, p Purpose) error {
	org := scope.Organization().ID()
	if org == uuid.Nil || (p != PurposeData && p != PurposeIndex) {
		return ErrInvalid
	}
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		recs, err := s.store.List(ctx, tx, org)
		if err != nil {
			return err
		}
		var newest uint32
		for _, r := range recs {
			if r.State == StateDestroyed {
				return ErrDestroyed
			}
			if r.Purpose == p {
				newest = max(newest, r.Version)
			}
		}
		if newest == 0 {
			return ErrNoKey
		}
		if len(recs) >= MaxKeys {
			return ErrInvalid
		}
		if err = s.store.Retire(ctx, tx, org, p); err != nil {
			return err
		}
		_, err = s.addVersion(ctx, tx, org, p, newest+1)
		return err
	})
	s.cache.drop(org)
	return err
}

// addVersion generates a key, wraps it under the reference the policy names for the Organization and stores it as the active one.
func (s *Service) addVersion(ctx context.Context, tx tenancy.Tx, org uuid.UUID, p Purpose, version uint32) (bool, error) {
	ref, err := s.refs.RefFor(ctx, org)
	if err != nil {
		return false, providerError(err)
	}
	key, err := newDataKey()
	if err != nil {
		return false, err
	}
	defer clear(key[:])
	wrapped, err := s.provider.Wrap(ctx, ref, key[:], wrapContext(org, string(p), version))
	if err != nil {
		return false, providerError(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return false, ErrKeyUnavailable
	}
	made, err := s.store.Insert(ctx, tx, org, KeyRecord{ID: id, Purpose: p, Version: version, State: StateActive, Ref: ref, Wrapped: NewWrapped(wrapped)})
	if made {
		s.log.LogAttrs(ctx, slog.LevelInfo, "crypt: key made", slog.String("org", org.String()), slog.String("purpose", string(p)), slog.Uint64("version", uint64(version)), slog.String("ref", string(ref)))
	}
	return made, err
}

// Rewrap wraps every key of the Organization again under the reference the policy now names, and returns how many it changed. It
// is what an operator runs for each Organization (a page of them at a time, from a job) after the key-encryption key was
// replaced: the data keys themselves, and so every sealed value, stay as they are. The old reference must still unwrap while
// it runs. A key already under the right reference is left alone, so the run can be repeated and resumed.
func (s *Service) Rewrap(ctx context.Context, scope tenancy.Scope) (int, error) {
	org := scope.Organization().ID()
	if org == uuid.Nil {
		return 0, ErrInvalid
	}
	changed := 0
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		changed = 0
		ref, err := s.refs.RefFor(ctx, org)
		if err != nil {
			return providerError(err)
		}
		recs, err := s.store.List(ctx, tx, org)
		if err != nil {
			return err
		}
		for _, r := range recs {
			if r.State == StateDestroyed || r.Ref == ref {
				continue
			}
			if err = s.rewrapOne(ctx, tx, org, r, ref); err != nil {
				return err
			}
			changed++
		}
		return nil
	})
	s.cache.drop(org)
	return changed, err
}

func (s *Service) rewrapOne(ctx context.Context, tx tenancy.Tx, org uuid.UUID, r KeyRecord, ref KeyRef) error {
	bound := wrapContext(org, string(r.Purpose), r.Version)
	raw, err := s.provider.Unwrap(ctx, r.Ref, r.Wrapped.b, bound)
	if err != nil {
		return providerError(err)
	}
	defer clear(raw)
	wrapped, err := s.provider.Wrap(ctx, ref, raw, bound)
	if err != nil {
		return providerError(err)
	}
	s.log.LogAttrs(ctx, slog.LevelInfo, "crypt: key rewrapped", slog.String("org", org.String()), slog.String("purpose", string(r.Purpose)), slog.Uint64("version", uint64(r.Version)), slog.String("from", string(r.Ref)), slog.String("to", string(ref)))
	return s.store.Rewrap(ctx, tx, org, r.ID, ref, NewWrapped(wrapped))
}

// Shred destroys the Organization's keys: the wrapped bytes are removed from the store and what the Organization sealed can never
// be read again, by anyone, including this process (its memory is cleared too). It cannot be undone, and a copy of the table
// kept in a backup can still be unwrapped for as long as the key-encryption key lives: shredding is complete when the backups of
// the keys have expired, or the reference is revoked (docs/crypt.md).
func (s *Service) Shred(ctx context.Context, scope tenancy.Scope) error {
	org := scope.Organization().ID()
	if org == uuid.Nil {
		return ErrInvalid
	}
	err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return s.store.Destroy(ctx, tx, org)
	})
	s.cache.drop(org)
	if err == nil {
		s.log.LogAttrs(ctx, slog.LevelWarn, "crypt: keys destroyed", slog.String("org", org.String()))
	}
	return err
}
