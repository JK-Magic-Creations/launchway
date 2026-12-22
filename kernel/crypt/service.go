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
	// DefaultProviderTimeout is the longest one call to the key service may take.
	DefaultProviderTimeout = 10 * time.Second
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
	// Directory keeps the wrapped keys of the directory, which seal the values that belong to no Organization (SealDirectory).
	// Optional: a service without one refuses the directory's calls with ErrNotConfigured.
	Directory DirectoryKeyStore
	// Refs says which key-encryption key wraps an Organization's next key. Required.
	Refs RefPolicy
	// Clock times the cache. Required: the real clock is chosen where the program is wired.
	Clock clock.Clock
	// Logger receives one line for a key loaded, rotated, rewrapped or destroyed: Organization, purpose, version, reference and
	// never a key. Optional.
	Logger *slog.Logger
	// CacheOrgs is how many Organizations' keys are held in memory (DefaultCacheOrgs when zero).
	CacheOrgs int
	// CacheTTL is how long an Organization's keys are trusted before the store is read again (DefaultCacheTTL when zero). Each
	// entry lives up to a tenth less, chosen at random, so that refreshes spread out.
	CacheTTL time.Duration
	// ProviderTimeout is how long one call to the provider may take (DefaultProviderTimeout when zero). A provider that does
	// not answer in time is ErrKeyUnavailable.
	ProviderTimeout time.Duration
}

// Service seals and opens values for Organizations, and keeps their keys.
type Service struct {
	provider KeyProvider
	store    KeyStore
	dir      DirectoryKeyStore
	refs     RefPolicy
	log      *slog.Logger
	cache    *cache
	timeout  time.Duration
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
	if cfg.ProviderTimeout <= 0 {
		cfg.ProviderTimeout = DefaultProviderTimeout
	}
	logger := cfg.Logger
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &Service{provider: cfg.Provider, store: cfg.Store, dir: cfg.Directory, refs: cfg.Refs, log: logger, cache: newCache(cfg.Clock, cfg.CacheOrgs, cfg.CacheTTL), timeout: cfg.ProviderTimeout}, nil
}

// Seal seals plaintext for one column of one row of the Organization of scope, under the Organization's active data key. tx is
// the transaction the caller is in: it is used only when the keys are not in memory. The row is the row's id: a value is sealed
// for the row it will be stored in, and for no other.
func (s *Service) Seal(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col Column, row uuid.UUID, plaintext []byte) (Sealed, error) {
	b := Binding{Org: scopeOrg(scope), Column: col, Row: row}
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
	b := Binding{Org: scopeOrg(scope), Column: col, Row: row}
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
	org := scopeOrg(scope)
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
	org := scopeOrg(scope)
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

// A blind index holds the key version in one byte: a purpose has at most MaxKeys versions, so this stops compiling if MaxKeys grows
// past what a byte holds.
const _ = uint(255 - MaxKeys)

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
// another process since the entry was loaded. A version unknown to an entry read less than minRefresh ago is ErrStale, not
// ErrNoKey: that read may predate the rotation. A version unknown after a read made now is ErrNoKey: versions are never removed,
// so the Organization never had it.
func (s *Service) keyOfVersion(ctx context.Context, tx tenancy.Tx, org uuid.UUID, p Purpose, version uint32) (k [keyLen]byte, err error) {
	e, err := s.entry(ctx, tx, org)
	if err != nil {
		return k, err
	}
	id := keyID{p, version}
	if _, known := e.records[id]; !known {
		if s.cache.clock.Since(e.loaded) < minRefresh {
			return k, ErrStale
		}
		s.cache.expire(org)
		if e, err = s.entry(ctx, tx, org); err != nil {
			return k, err
		}
	}
	return s.unwrapped(ctx, e, id)
}

// lead reads the Organization's keys for every caller that waits on the flight, and lands the flight whatever comes of it.
func (s *Service) lead(ctx context.Context, tx tenancy.Tx, org uuid.UUID, f *flight) (*orgKeys, error) {
	defer s.cache.land(org, f)
	return s.load(ctx, tx, org)
}

// entry returns the Organization's keys from memory, or reads them from the store with the caller's transaction. Many callers
// that need the same keys at once make one read: the others wait for it. An Organization whose keys were destroyed is never
// served again by this process, whatever a transaction with an older snapshot still sees.
func (s *Service) entry(ctx context.Context, tx tenancy.Tx, org uuid.UUID) (*orgKeys, error) {
	for {
		if s.cache.isDead(org) {
			return nil, ErrDestroyed
		}
		if e, fresh := s.cache.get(org); fresh {
			return e, nil
		}
		f, leader := s.cache.join(org)
		if leader {
			return s.lead(ctx, tx, org, f)
		}
		select {
		case <-f.done:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// load reads the Organization's keys and puts them in memory. It reads them only in a transaction whose statements each see what
// was committed before they began (tenancy.ReadsCommitted): a transaction that keeps the snapshot of its start may be older than a
// shred, and its rows would show keys that are destroyed. The entry's life is counted from before the read, so that it ends at
// most a TTL after any change the read could have missed.
func (s *Service) load(ctx context.Context, tx tenancy.Tx, org uuid.UUID) (*orgKeys, error) {
	now := s.cache.clock.Now()
	var recs []KeyRecord
	var err error
	switch {
	case org == DirectoryID() && s.dir == nil:
		return nil, ErrNotConfigured
	case org == DirectoryID():
		// The directory's keys are never destroyed, so a transaction that keeps an older snapshot cannot see a key that is
		// gone: it is read in whatever transaction the caller is in.
		recs, err = s.dir.List(ctx, tx)
	case !tenancy.ReadsCommitted(ctx):
		return nil, ErrSnapshot
	default:
		recs, err = s.store.List(ctx, tx, org)
	}
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, ErrNoKey
	}
	e := &orgKeys{org: org, loaded: now, expires: now.Add(s.cache.ttl - s.cache.jitter()), records: map[keyID]KeyRecord{}, active: map[Purpose]uint32{}, keys: map[keyID]*heldKey{},
		unwrapping: make(chan struct{}, 1)}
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
	if e.shredded {
		s.cache.bury(org)
		return nil, ErrDestroyed
	}
	if !s.cache.put(e) {
		return nil, ErrDestroyed
	}
	return e, nil
}

// providerWrap and providerUnwrap call the provider with the longest time one call may take.
func (s *Service) providerWrap(ctx context.Context, ref KeyRef, key, bound []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	out, err := s.provider.Wrap(ctx, ref, key, bound)
	if err != nil {
		return nil, providerError(err)
	}
	return out, nil
}

func (s *Service) providerUnwrap(ctx context.Context, ref KeyRef, wrapped, bound []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	out, err := s.provider.Unwrap(ctx, ref, wrapped, bound)
	if err != nil {
		return nil, providerError(err)
	}
	return out, nil
}

// Warm reads the Organization's keys and unwraps the active one of each purpose, in a transaction of its own. A caller that is
// about to open a transaction for work that seals or opens values calls it first, so that the call to the key service does not
// happen inside that transaction: it is made once, here, and the keys are in memory when the transaction needs them. Warm leaves
// the entry and the active keys at least half a TTL to live (it reads and unwraps again when less is left), so that a transaction
// that keeps one snapshot can seal and open for that long after Warm returns. Retired versions are unwrapped when a value names
// them, not here.
func (s *Service) Warm(ctx context.Context, scope tenancy.Scope) error {
	org := scopeOrg(scope)
	if org == uuid.Nil {
		return ErrInvalid
	}
	return s.warm(ctx, org, func() (e *orgKeys, err error) {
		err = tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			e, err = s.entry(ctx, tx, org)
			return err
		})
		return e, err
	})
}

// WarmIn is Warm for a caller that is already in a transaction, which it reads the keys with when they are not in memory (as Seal does; the
// transaction must read what is committed, or the keys must be in memory already). A unit of work that is going to seal or open values
// under a lock calls it before it takes the lock, so that the call to the key service is made there and never under the lock.
func (s *Service) WarmIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	org := scopeOrg(scope)
	if org == uuid.Nil {
		return ErrInvalid
	}
	return s.warm(ctx, org, func() (*orgKeys, error) { return s.entry(ctx, tx, org) })
}

// warm leaves the entry of the Organization, read with load when it is not in memory, and its active keys with at least the margin to live.
func (s *Service) warm(ctx context.Context, org uuid.UUID, load func() (*orgKeys, error)) error {
	if e, fresh := s.cache.get(org); fresh && !s.cache.lasts(e, s.cache.margin(), nil) {
		s.cache.expire(org)
	}
	e, err := load()
	if err != nil {
		return err
	}
	for _, id := range e.activeIDs() {
		if !s.cache.lasts(e, s.cache.margin(), []keyID{id}) {
			s.cache.forgetKey(e, id)
		}
		key, err := s.unwrapped(ctx, e, id)
		if err != nil {
			return err
		}
		clear(key[:])
	}
	return nil
}

// unwrapped returns a copy of the key, asking the provider the first time. One caller at a time asks for the keys of an
// Organization; another waits for it no longer than its own context allows nor than the provider's timeout, and then gives up:
// with its context's error, or ErrKeyUnavailable.
func (s *Service) unwrapped(ctx context.Context, e *orgKeys, id keyID) (k [keyLen]byte, err error) {
	if cached, ok := s.cache.keyOf(e, id); ok {
		return cached, nil
	}
	wait, cancel := context.WithTimeout(ctx, s.timeout)
	select {
	case e.unwrapping <- struct{}{}:
		cancel()
	case <-wait.Done():
		cancel()
		if err = ctx.Err(); err != nil {
			return k, err
		}
		return k, ErrKeyUnavailable
	}
	defer func() { <-e.unwrapping }()
	if cached, ok := s.cache.keyOf(e, id); ok {
		return cached, nil
	}
	rec, ok := e.records[id]
	if !ok {
		return k, ErrNoKey
	}
	raw, err := s.providerUnwrap(ctx, rec.Ref, rec.Wrapped.b, wrapContext(e.org, string(id.purpose), id.version))
	if err != nil {
		return k, err
	}
	defer clear(raw)
	if len(raw) != keyLen {
		return k, ErrKeyRefused
	}
	copy(k[:], raw)
	s.cache.remember(e, id, &k)
	s.log.LogAttrs(ctx, slog.LevelDebug, "crypt: key unwrapped", slog.String("org", e.org.String()), slog.String("purpose", string(id.purpose)), slog.Uint64("version", uint64(id.version)), slog.String("ref", string(rec.Ref)))
	return k, nil
}

// providerError keeps only the class of what a provider said: it names no key, and the provider's own text is not relied on to be
// free of one. A wrapped key the provider will not open is ErrKeyRefused, so that it is not taken for a sealed value that does not
// open.
func providerError(err error) error {
	if errors.Is(err, ErrCannotOpen) {
		return ErrKeyRefused
	}
	for _, known := range []error{ErrKeyRevoked, ErrUnknownRef, ErrKeyUnavailable} {
		if errors.Is(err, known) {
			return known
		}
	}
	return ErrKeyUnavailable
}

// CachedOrganizations is how many Organizations' keys are in memory, for a test of the bound.
func (s *Service) CachedOrganizations() int { return s.cache.size() }

// ShredBound is how long after a shred commits another server may still seal with the Organization's keys: its CacheTTL. A part
// that keeps keys derived from them longer would stretch it, so it keeps them no longer than this.
func (s *Service) ShredBound() time.Duration { return s.cache.ttl }

// Forget drops the Organization's keys from memory (clearing them). The next call reads them again.
func (s *Service) Forget(org uuid.UUID) { s.cache.drop(org) }
