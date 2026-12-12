package crypt

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"errors"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Defaults of the cache: how many Organizations' keys are held, and for how long before they are read again.
const (
	DefaultCacheOrgs = 10_000
	DefaultCacheTTL  = 5 * time.Minute
	// minRefresh is how soon an entry may be reloaded because a value names a version it does not hold: a value made up by an
	// attacker must not cost a read each time.
	minRefresh = time.Second
)

// Config is what a Service needs.
type Config struct {
	// Provider wraps and unwraps data keys. Required.
	Provider KeyProvider
	// Store keeps the wrapped keys. Required.
	Store KeyStore
	// Refs says which key-encryption key wraps an Organization's next key. Required.
	Refs RefPolicy
	// Clock times the cache. Required: the real clock is chosen where the program is wired.
	Clock clock.Clock
	// Logger receives one line for a key loaded, rotated, rewrapped or destroyed: Organization, purpose, version, reference and
	// never a key. Optional.
	Logger *slog.Logger
	// CacheOrgs is how many Organizations' keys are held in memory (DefaultCacheOrgs when zero).
	CacheOrgs int
	// CacheTTL is how long an Organization's keys are trusted before the store is read again (DefaultCacheTTL when zero).
	CacheTTL time.Duration
}

// Service seals and opens values for Organizations, and keeps their keys.
type Service struct {
	provider KeyProvider
	store    KeyStore
	refs     RefPolicy
	log      *slog.Logger
	cache    *cache
}

// New makes a Service.
func New(cfg Config) (*Service, error) {
	if cfg.Provider == nil || cfg.Store == nil || cfg.Refs == nil || cfg.Clock == nil {
		return nil, ErrNotConfigured
	}
	if cfg.CacheOrgs <= 0 {
		cfg.CacheOrgs = DefaultCacheOrgs
	}
	if cfg.CacheTTL <= 0 {
		cfg.CacheTTL = DefaultCacheTTL
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Service{provider: cfg.Provider, store: cfg.Store, refs: cfg.Refs, log: logger, cache: newCache(cfg.Clock, cfg.CacheOrgs, cfg.CacheTTL)}, nil
}

// Seal seals plaintext for one column of one row of the Organization of scope, under the Organization's active data key. tx is
// the transaction the caller is in: it is used only when the keys are not in memory. The row is the row's id: a value is sealed
// for the row it will be stored in, and for no other.
func (s *Service) Seal(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col Column, row uuid.UUID, plaintext []byte) (Sealed, error) {
	b := Binding{Org: scope.Organization().ID(), Column: col, Row: row}
	if !b.valid() || !strings.HasSuffix(col.name, "_sealed") {
		return Sealed{}, ErrInvalid
	}
	if len(plaintext) > MaxPlaintext {
		return Sealed{}, ErrTooLarge
	}
	key, version, err := s.activeKey(ctx, tx, b.Org, PurposeData)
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

// Open returns the plaintext of a value sealed for this Organization, column and row. A value that is whole but was made for
// another Organization, column or row does not open: ErrCannotOpen.
func (s *Service) Open(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col Column, row uuid.UUID, sealed Sealed) ([]byte, error) {
	b := Binding{Org: scope.Organization().ID(), Column: col, Row: row}
	if !b.valid() || !strings.HasSuffix(col.name, "_sealed") || sealed.IsZero() {
		return nil, ErrInvalid
	}
	key, err := s.keyOfVersion(ctx, tx, b.Org, PurposeData, sealed.KeyVersion())
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	return openBytes(&key, sealed.b, b.associatedData())
}

// BlindLen is the length of a blind index value: one byte for the version of the index key, then 32 bytes of HMAC-SHA-256.
const BlindLen = 1 + sha256.Size

// Blind computes the blind index of value for a column, with the Organization's active index key. Equal values of the same
// column of the same Organization give equal blind indexes, and nothing else does: it lets a query find a row by equality
// without the database ever holding the value (docs/crypt.md says what it still leaks). The caller normalises the value
// (case, spaces) before it asks, the same way when it stores and when it looks up.
func (s *Service) Blind(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col Column, value []byte) ([]byte, error) {
	org := scope.Organization().ID()
	if org == uuid.Nil || col.IsZero() || !strings.HasSuffix(col.name, "_bidx") {
		return nil, ErrInvalid
	}
	key, version, err := s.activeKey(ctx, tx, org, PurposeIndex)
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	return blindOf(&key, version, col, value), nil
}

// BlindCandidates is Blind for a lookup: one value for every version of the index key the Organization still has that can have
// made an index, newest first, to be matched with `= ANY($1)`. Normally that is one value.
func (s *Service) BlindCandidates(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col Column, value []byte) ([][]byte, error) {
	org := scope.Organization().ID()
	if org == uuid.Nil || col.IsZero() || !strings.HasSuffix(col.name, "_bidx") {
		return nil, ErrInvalid
	}
	e, err := s.entry(ctx, tx, org)
	if err != nil {
		return nil, err
	}
	var out [][]byte
	for v := e.active[PurposeIndex]; v >= 1; v-- {
		rec, ok := e.records[keyID{PurposeIndex, v}]
		if !ok || rec.State == StateDestroyed {
			continue
		}
		key, kerr := s.unwrapped(ctx, e, keyID{PurposeIndex, v})
		if kerr != nil {
			return nil, kerr
		}
		out = append(out, blindOf(&key, v, col, value))
		clear(key[:])
	}
	return out, nil
}

func blindOf(key *[keyLen]byte, version uint32, col Column, value []byte) []byte {
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("launchway/crypt/v1/blind\x00"))
	for _, f := range [][]byte{[]byte(col.table), []byte(col.name), value} {
		mac.Write(binary.AppendUvarint(nil, uint64(len(f))))
		mac.Write(f)
	}
	var number [4]byte
	binary.BigEndian.PutUint32(number[:], version)
	return mac.Sum([]byte{number[3]})
}

// EqualBlind compares two blind index values in constant time.
func EqualBlind(a, b []byte) bool { return len(a) == BlindLen && subtle.ConstantTimeCompare(a, b) == 1 }

// activeKey returns a copy of the active key of the purpose and its version; the caller clears it.
func (s *Service) activeKey(ctx context.Context, tx tenancy.Tx, org uuid.UUID, p Purpose) (k [keyLen]byte, version uint32, err error) {
	e, err := s.entry(ctx, tx, org)
	if err != nil {
		return k, 0, err
	}
	version = e.active[p]
	if version == 0 {
		return k, 0, ErrNoKey
	}
	k, err = s.unwrapped(ctx, e, keyID{p, version})
	return k, version, err
}

// keyOfVersion returns a copy of the key of a version: from memory, or after one read when the Organization has rotated in
// another process since the entry was loaded.
func (s *Service) keyOfVersion(ctx context.Context, tx tenancy.Tx, org uuid.UUID, p Purpose, version uint32) (k [keyLen]byte, err error) {
	e, err := s.entry(ctx, tx, org)
	if err != nil {
		return k, err
	}
	id := keyID{p, version}
	if _, known := e.records[id]; !known && s.cache.clock.Since(e.loaded) >= minRefresh {
		s.cache.drop(org)
		if e, err = s.entry(ctx, tx, org); err != nil {
			return k, err
		}
	}
	return s.unwrapped(ctx, e, id)
}

// entry returns the Organization's keys from memory, or reads them from the store with the caller's transaction.
func (s *Service) entry(ctx context.Context, tx tenancy.Tx, org uuid.UUID) (*orgKeys, error) {
	if e := s.cache.get(org); e != nil {
		if e.shredded {
			return nil, ErrDestroyed
		}
		return e, nil
	}
	recs, err := s.store.List(ctx, tx, org)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, ErrNoKey
	}
	e := &orgKeys{org: org, loaded: s.cache.clock.Now(), records: map[keyID]KeyRecord{}, active: map[Purpose]uint32{}, keys: map[keyID]*[keyLen]byte{}}
	for _, r := range recs {
		e.records[keyID{r.Purpose, r.Version}] = r
		switch r.State {
		case StateActive:
			e.active[r.Purpose] = r.Version
		case StateDestroyed:
			e.shredded = true
		case StateRetired:
		}
	}
	s.cache.put(e)
	if e.shredded {
		return nil, ErrDestroyed
	}
	return e, nil
}

// unwrapped returns a copy of the key, asking the provider the first time.
func (s *Service) unwrapped(ctx context.Context, e *orgKeys, id keyID) (k [keyLen]byte, err error) {
	if cached, ok := s.cache.keyOf(e, id); ok {
		return cached, nil
	}
	rec, ok := e.records[id]
	if !ok {
		return k, ErrNoKey
	}
	raw, err := s.provider.Unwrap(ctx, rec.Ref, rec.Wrapped.b, wrapContext(e.org, string(id.purpose), id.version))
	if err != nil {
		return k, providerError(err)
	}
	defer clear(raw)
	if len(raw) != keyLen {
		return k, ErrCannotOpen
	}
	copy(k[:], raw)
	s.cache.remember(e, id, &k)
	s.log.LogAttrs(ctx, slog.LevelDebug, "crypt: key unwrapped", slog.String("org", e.org.String()), slog.String("purpose", string(id.purpose)), slog.Uint64("version", uint64(id.version)), slog.String("ref", string(rec.Ref)))
	return k, nil
}

// providerError keeps only the class of what a provider said: it names no key, and the provider's own text is not relied on to be
// free of one.
func providerError(err error) error {
	for _, known := range []error{ErrKeyRevoked, ErrUnknownRef, ErrKeyUnavailable, ErrCannotOpen} {
		if errors.Is(err, known) {
			return known
		}
	}
	return ErrKeyUnavailable
}

// CachedOrganizations is how many Organizations' keys are in memory, for a test of the bound.
func (s *Service) CachedOrganizations() int { return s.cache.size() }

// Forget drops the Organization's keys from memory (clearing them). The next call reads them again.
func (s *Service) Forget(org uuid.UUID) { s.cache.drop(org) }
