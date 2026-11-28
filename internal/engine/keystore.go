package engine

import (
	"context"

	"github.com/jk-magic-creations/launchway/internal/keyring"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// keyStore lets the keyring keep its Organization keys in internal/store (the keyring imports nothing of Launchway's, and
// the store imports nothing but the standard library).
type keyStore struct{ k *store.Keys }

var _ keyring.KeyStore = keyStore{}

func toDEK(r store.DEKRecord) keyring.DEKRecord             { return keyring.DEKRecord(r) }
func fromDEK(r keyring.DEKRecord) store.DEKRecord           { return store.DEKRecord(r) }
func toBaseKEK(r store.BaseKEKRecord) keyring.BaseKEKRecord { return keyring.BaseKEKRecord(r) }

func (s keyStore) DEK(ctx context.Context, org, purpose string, version uint32) (keyring.DEKRecord, bool, error) {
	r, ok, err := s.k.DEK(ctx, org, purpose, version)
	return toDEK(r), ok, err
}
func (s keyStore) NewestDEK(ctx context.Context, org, purpose string) (uint32, bool, error) {
	return s.k.NewestDEK(ctx, org, purpose)
}
func (s keyStore) PutDEK(ctx context.Context, r keyring.DEKRecord) error {
	return s.k.PutDEK(ctx, fromDEK(r))
}
func (s keyStore) DEKs(ctx context.Context) ([]keyring.DEKRecord, error) {
	rs, err := s.k.DEKs(ctx)
	out := make([]keyring.DEKRecord, 0, len(rs))
	for _, r := range rs {
		out = append(out, toDEK(r))
	}
	return out, err
}
func (s keyStore) RewrapDEK(ctx context.Context, r keyring.DEKRecord, kek uint32, wrapped string) (bool, error) {
	return s.k.RewrapDEK(ctx, fromDEK(r), kek, wrapped)
}
func (s keyStore) CountDEKsUnder(ctx context.Context, org string, kek uint32) (int, error) {
	return s.k.CountDEKsUnder(ctx, org, kek)
}
func (s keyStore) DeleteDEKsUnder(ctx context.Context, org string, kek uint32) error {
	return s.k.DeleteDEKsUnder(ctx, org, kek)
}
func (s keyStore) BaseKEKs(ctx context.Context, org string) ([]keyring.BaseKEKRecord, error) {
	rs, err := s.k.BaseKEKs(ctx, org)
	out := make([]keyring.BaseKEKRecord, 0, len(rs))
	for _, r := range rs {
		out = append(out, toBaseKEK(r))
	}
	return out, err
}
func (s keyStore) PutBaseKEK(ctx context.Context, r keyring.BaseKEKRecord) error {
	return s.k.PutBaseKEK(ctx, store.BaseKEKRecord(r))
}
func (s keyStore) SetBaseKEKWrap(ctx context.Context, org string, version uint32, holder, wrapped, old string) (bool, error) {
	return s.k.SetBaseKEKWrap(ctx, org, version, holder, wrapped, old)
}
func (s keyStore) RetireBaseKEK(ctx context.Context, org string, version uint32, at int64) error {
	return s.k.RetireBaseKEK(ctx, org, version, at)
}
func (s keyStore) BasesWithKeys(ctx context.Context) ([]string, error) { return s.k.BasesWithKeys(ctx) }
func (s keyStore) ShredBase(ctx context.Context, org string) (int, int, error) {
	return s.k.ShredBase(ctx, org)
}
func (s keyStore) DeleteBaseKEK(ctx context.Context, org string, version uint32) error {
	return s.k.DeleteBaseKEK(ctx, org, version)
}
