package crypt

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Left is how many keys of the Organization, destroyed ones apart, are not under ref: what still needs an old key-encryption key.
// A key that is under ref is unwrapped, so other bytes put into the keyring under the same name are an error and not a success.
func (s *Service) Left(ctx context.Context, scope tenancy.Scope, ref KeyRef) (int, error) {
	org := scopeOrg(scope)
	if org == uuid.Nil {
		return 0, ErrInvalid
	}
	recs, err := s.readKeys(ctx, scope, org)
	if err != nil {
		return 0, err
	}
	return s.left(ctx, org, recs, ref)
}

// DirectoryLeft is Left for the keys that belong to no Organization, the peer keys among them.
func (s *Service) DirectoryLeft(ctx context.Context, read GlobalDoor, ref KeyRef) (int, error) {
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
	return s.left(ctx, DirectoryID(), recs, ref)
}

func (s *Service) left(ctx context.Context, org uuid.UUID, recs []KeyRecord, ref KeyRef) (n int, err error) {
	for _, r := range recs {
		switch {
		case r.State == StateDestroyed:
		case r.Ref != ref:
			n++
		default:
			raw, uerr := s.providerUnwrap(ctx, r.Ref, r.Wrapped.b, wrapContext(org, string(r.Purpose), r.Version))
			clear(raw)
			if uerr != nil {
				err = uerr
			}
		}
	}
	return n, err
}
