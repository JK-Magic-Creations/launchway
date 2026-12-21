package crypt_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// marker is a plaintext no key, error or log line may ever contain.
const marker = "PLAINTEXT-MARKER-4f1c9d"

// countingStore counts the reads of the store, so a test can say how many trips the service makes.
type countingStore struct {
	crypt.KeyStore
	lists atomic.Int64
}

func (c *countingStore) List(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]crypt.KeyRecord, error) {
	c.lists.Add(1)
	return c.KeyStore.List(ctx, tx, org)
}

// logBuffer collects every log line of a service.
type logBuffer struct{ bytes.Buffer }

func (l *logBuffer) logger() *slog.Logger {
	return slog.New(slog.NewTextHandler(l, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

type world struct {
	t     *testing.T
	svc   *crypt.Service
	ring  *crypt.Keyring
	store *countingStore
	clock *clock.Fake
	logs  *logBuffer
	a, b  tenancy.Scope
	cell  *wall.Cell
	cfg   crypt.Config
}

func keyBytes(seed byte) []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = seed + byte(i)
	}
	return k
}

func newWorld(t *testing.T, tune func(*crypt.Config)) *world {
	t.Helper()
	ring, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{"kek-1": keyBytes(1), "kek-2": keyBytes(77)})
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, ring: ring, store: &countingStore{KeyStore: keystore.New()}, clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), logs: &logBuffer{}}
	w.cfg = crypt.Config{Provider: ring, Store: w.store, Refs: crypt.FixedRef("kek-1"), Clock: w.clock, Logger: w.logs.logger()}
	if tune != nil {
		tune(&w.cfg)
	}
	w.svc = w.build()
	cell, url := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{w.svc.Participant()}})
	testlib.Guard(t, url, marker)
	w.cell = cell
	w.a, w.b = wall.NewOrganization(t, cell, "org-a"), wall.NewOrganization(t, cell, "org-b")
	t.Cleanup(func() { testlib.ScanText(t, "the log of the service", w.logs.String(), marker) })
	return w
}

func (w *world) build() *crypt.Service {
	w.t.Helper()
	svc, err := crypt.New(w.cfg)
	if err != nil {
		w.t.Fatal(err)
	}
	return svc
}

func (w *world) column(name string) crypt.Column {
	w.t.Helper()
	col, err := crypt.SealedColumn("kernel.org_example", name)
	if err != nil {
		w.t.Fatal(err)
	}
	return col
}

// in runs fn in a transaction bound to the Organization.
func (w *world) in(scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, fn)
}

func (w *world) seal(svc *crypt.Service, scope tenancy.Scope, col crypt.Column, row uuid.UUID, text string) crypt.Sealed {
	w.t.Helper()
	var out crypt.Sealed
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = svc.Seal(ctx, tx, scope, col, row, []byte(text))
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *world) open(svc *crypt.Service, scope tenancy.Scope, col crypt.Column, row uuid.UUID, s crypt.Sealed) ([]byte, error) {
	w.t.Helper()
	var out []byte
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = svc.Open(ctx, tx, scope, col, row, s)
		return err
	})
	return out, err
}

func (w *world) provision(scope tenancy.Scope) {
	w.t.Helper()
	if err := w.svc.Provision(w.t.Context(), scope); err != nil {
		w.t.Fatal(err)
	}
}

func TestAValueSealedForOneRowOpensThereAndNowhereElse(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	w.provision(w.b)
	col, other, row := w.column("token_sealed"), w.column("other_sealed"), uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, marker)
	if got, err := w.open(w.svc, w.a, col, row, sealed); err != nil || string(got) != marker {
		t.Fatalf("the value did not open where it belongs: %q, %v", got, err)
	}
	if bytes.Contains(sealed.Bytes(), []byte(marker)) {
		t.Fatal("the sealed value holds the plaintext")
	}
	for name, try := range map[string]func() ([]byte, error){
		"another row":    func() ([]byte, error) { return w.open(w.svc, w.a, col, uuid.New(), sealed) },
		"another column": func() ([]byte, error) { return w.open(w.svc, w.a, other, row, sealed) },
		"another Organization": func() ([]byte, error) {
			return w.open(w.svc, w.b, col, row, sealed)
		},
	} {
		if got, err := try(); !errors.Is(err, crypt.ErrCannotOpen) || got != nil {
			t.Errorf("a value copied to %s: %q, %v", name, got, err)
		}
	}
}

func TestAnOrganizationWithoutKeysSealsNothingAndDestroyedKeysStayDestroyed(t *testing.T) {
	w := newWorld(t, nil)
	col := w.column("token_sealed")
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, serr := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x"))
		return serr
	})
	if !errors.Is(err, crypt.ErrNoKey) {
		t.Fatalf("sealing with no key: %v", err)
	}
	w.provision(w.a)
	w.provision(w.a) // again: it finds its own keys
	row := uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, marker)
	if err = w.svc.Shred(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	for _, svc := range []*crypt.Service{w.svc, w.build()} {
		if _, err = w.open(svc, w.a, col, row, sealed); !errors.Is(err, crypt.ErrDestroyed) {
			t.Errorf("after the shred a value opened or failed otherwise: %v", err)
		}
	}
	if err = w.svc.Provision(t.Context(), w.a); !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("an Organization whose keys were destroyed got new ones: %v", err)
	}
	if err = w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("a destroyed key was rotated: %v", err)
	}
	w.provision(w.b) // another Organization is untouched
	if got, err := w.open(w.svc, w.b, col, row, w.seal(w.svc, w.b, col, row, "kept")); err != nil || string(got) != "kept" {
		t.Fatalf("the shred reached another Organization: %q, %v", got, err)
	}
}

// A transaction whose snapshot predates a shred still sees the live keys. It must not put them back in memory for the next
// transaction.
func TestATransactionThatStartedBeforeAShredCannotRefillTheCache(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, marker)
	w.svc.Forget(w.a.Organization().ID())
	var inside error
	shred := func() error { return w.svc.Shred(t.Context(), w.a) } // from a transaction of its own, which the one below cannot see
	err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true, Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
		if serr := shred(); serr != nil {
			return serr
		}
		_, inside = w.svc.Open(ctx, tx, w.a, col, row, sealed)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(inside, crypt.ErrDestroyed) {
		t.Errorf("a transaction that began before the shred opened a value after it: %v", inside)
	}
	if _, err = w.open(w.svc, w.a, col, row, sealed); !errors.Is(err, crypt.ErrDestroyed) {
		t.Fatalf("the next transaction opened a value of a shredded Organization: %v", err)
	}
	w.clock.Advance(24 * time.Hour)
	if _, err = w.open(w.svc, w.a, col, row, sealed); !errors.Is(err, crypt.ErrDestroyed) {
		t.Fatalf("a shredded Organization came back after the cache expired: %v", err)
	}
}

func TestRotationKeepsOldValuesReadable(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	old := w.seal(w.svc, w.a, col, row, "first")
	if err := w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	fresh := w.seal(w.svc, w.a, col, row, "second")
	if old.KeyVersion() != 1 || fresh.KeyVersion() != 2 {
		t.Fatalf("key versions %d and %d, want 1 and 2", old.KeyVersion(), fresh.KeyVersion())
	}
	for text, s := range map[string]crypt.Sealed{"first": old, "second": fresh} {
		if got, err := w.open(w.svc, w.a, col, row, s); err != nil || string(got) != text {
			t.Errorf("%s: %q, %v", text, got, err)
		}
	}
	if err := w.svc.Rotate(t.Context(), tenancy.Scope{}, crypt.PurposeData); !errors.Is(err, crypt.ErrInvalid) {
		t.Errorf("a rotation with no Organization: %v", err)
	}
	if err := w.svc.Rotate(t.Context(), w.b, crypt.PurposeData); !errors.Is(err, crypt.ErrNoKey) {
		t.Errorf("a rotation of keys that were never made: %v", err)
	}
}

func TestAProcessThatMissesARotationReadsTheNewVersionAfterOneRead(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	other := w.build() // a second server, with its own memory
	w.seal(other, w.a, col, row, "warm the other server's cache")
	if err := w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	fresh := w.seal(w.svc, w.a, col, row, "made after the rotation")
	w.clock.Advance(2 * time.Second) // more than the refresh interval, less than the cache's life
	before := w.store.lists.Load()
	if got, err := w.open(other, w.a, col, row, fresh); err != nil || string(got) != "made after the rotation" {
		t.Fatalf("the other server could not read it: %q, %v", got, err)
	}
	if reads := w.store.lists.Load() - before; reads != 1 {
		t.Fatalf("the other server read the store %d times to learn of the new version, want 1", reads)
	}
	forged := fresh.Bytes()
	forged[5] = 99 // a value that names a version nobody made
	forgedValue, err := crypt.ParseSealed(forged)
	if err != nil {
		t.Fatal(err)
	}
	before = w.store.lists.Load()
	for range 20 {
		if _, err = w.open(other, w.a, col, row, forgedValue); err == nil {
			t.Fatal("a value naming a version nobody made opened")
		}
	}
	if reads := w.store.lists.Load() - before; reads > 1 {
		t.Fatalf("20 forged values cost %d reads of the store: an attacker can make the store work for each one", reads)
	}
}

func TestRewrapMovesEveryKeyToTheNewReferenceAndTheDataStaysReadable(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	if err := w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	sealed := w.seal(w.svc, w.a, col, row, marker)
	w.cfg.Refs = crypt.FixedRef("kek-2")
	moved := w.build()
	n, err := moved.Rewrap(t.Context(), w.a)
	if err != nil || n != 3 {
		t.Fatalf("rewrap changed %d keys (2 data versions and 1 index), %v", n, err)
	}
	if n, err = moved.Rewrap(t.Context(), w.a); err != nil || n != 0 {
		t.Fatalf("a second rewrap changed %d keys, %v", n, err)
	}
	w.ring.Revoke("kek-1") // the old key-encryption key is retired
	if got, oerr := w.open(w.build(), w.a, col, row, sealed); oerr != nil || string(got) != marker {
		t.Fatalf("after the old reference was revoked: %q, %v", got, oerr)
	}
}

func TestARevokedKeyEncryptionKeyIsACryptoShredOfWhatItProtects(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, marker)
	w.ring.Revoke("kek-1")
	fresh := w.build() // a server that starts after the revocation
	if _, err := w.open(fresh, w.a, col, row, sealed); !errors.Is(err, crypt.ErrKeyRevoked) {
		t.Fatalf("after the revocation: %v", err)
	}
	if err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, serr := fresh.Seal(ctx, tx, w.a, col, row, []byte("x"))
		return serr
	}); !errors.Is(err, crypt.ErrKeyRevoked) {
		t.Fatalf("sealing after the revocation: %v", err)
	}
}

// try seals and opens once for the Organization in a transaction of its own, and returns both errors.
func (w *world) try(svc *crypt.Service, scope tenancy.Scope, col crypt.Column, row uuid.UUID, sealed crypt.Sealed) (sealErr, openErr error) {
	w.t.Helper()
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, sealErr = svc.Seal(ctx, tx, scope, col, uuid.New(), []byte("x"))
		_, openErr = svc.Open(ctx, tx, scope, col, row, sealed)
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return sealErr, openErr
}

// A revocation happens at the key service, and the key rows do not change: a process that keeps the Organization warm all along must
// still ask the key service again once a TTL has passed since it unwrapped a key, and then fail.
func TestARevokedKeyEncryptionKeyStopsAProcessThatKeepsTheOrganizationWarmWithinOneTTL(t *testing.T) {
	const ttl = time.Minute
	w := newWorld(t, func(c *crypt.Config) { c.CacheTTL = ttl })
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, marker)
	w.clock.Advance(30 * time.Second) // the key was unwrapped half a TTL before the revocation
	w.ring.Revoke("kek-1")
	revoked := w.clock.Now()
	var lastSeal, lastOpen time.Time
	for range 24 { // eight minutes, a use every twenty seconds
		w.clock.Advance(20 * time.Second)
		sealErr, openErr := w.try(w.svc, w.a, col, row, sealed)
		for _, c := range []struct {
			err  error
			last *time.Time
		}{{sealErr, &lastSeal}, {openErr, &lastOpen}} {
			switch {
			case c.err == nil:
				*c.last = w.clock.Now()
			case !errors.Is(c.err, crypt.ErrKeyRevoked):
				t.Fatalf("after the revocation a call failed otherwise: %v", c.err)
			}
		}
	}
	if lastSeal.Sub(revoked) >= ttl || lastOpen.Sub(revoked) >= ttl {
		t.Fatalf("a warm process still sealed %v and opened %v after the key-encryption key was revoked, with a TTL of %v", lastSeal.Sub(revoked), lastOpen.Sub(revoked), ttl)
	}
}

// An explicit shred of a live Organization holds on another server, with a clock of its own, within one TTL: also for a transaction
// that began before the shred and still sees the live key rows, and for the new transactions after it.
func TestAnExplicitShredHoldsOnAnotherServerWithinOneTTLEvenForATransactionThatBeganBefore(t *testing.T) {
	const ttl = time.Minute
	w := newWorld(t, func(c *crypt.Config) { c.CacheTTL = ttl })
	w.provision(w.a)
	otherClock := clock.NewFake(time.Date(2031, 7, 8, 9, 10, 11, 0, time.UTC))
	cfg := w.cfg
	cfg.Clock = otherClock
	other, err := crypt.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(other, w.a, col, row, marker) // the other server holds the keys
	var sealErr, openErr error
	shred := func() error { return w.svc.Shred(t.Context(), w.a) } // on the first server, in a transaction of its own
	err = tenancy.InOrg(t.Context(), w.a, tenancy.Options{Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
		if _, oerr := other.Open(ctx, tx, w.a, col, row, sealed); oerr != nil { // the transaction has its snapshot now
			return oerr
		}
		if serr := shred(); serr != nil {
			return serr
		}
		otherClock.Advance(ttl)
		_, sealErr = other.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x"))
		_, openErr = other.Open(ctx, tx, w.a, col, row, sealed)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(sealErr, crypt.ErrSnapshot) || !errors.Is(openErr, crypt.ErrSnapshot) {
		t.Fatalf("a transaction that began before the shred, a TTL after it: seal %v, open %v", sealErr, openErr)
	}
	for range 3 {
		if sealErr, openErr = w.try(other, w.a, col, row, sealed); !errors.Is(sealErr, crypt.ErrDestroyed) || !errors.Is(openErr, crypt.ErrDestroyed) {
			t.Fatalf("a new transaction on the other server after the shred: seal %v, open %v", sealErr, openErr)
		}
		otherClock.Advance(ttl)
	}
}

// A transaction that keeps one snapshot is served from memory: the keys are read before it, by Warm, and not from its snapshot.
func TestARepeatableReadTransactionUsesTheKeysWarmedBeforeIt(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	w.svc.Forget(w.a.Organization().ID())
	col, row := w.column("token_sealed"), uuid.New()
	sealIn := func() error {
		return tenancy.InOrg(t.Context(), w.a, tenancy.Options{Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.Seal(ctx, tx, w.a, col, row, []byte("x"))
			return err
		})
	}
	if err := sealIn(); !errors.Is(err, crypt.ErrSnapshot) {
		t.Fatalf("keys read from the snapshot of a repeatable read transaction: %v", err)
	}
	if err := w.svc.Warm(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	if err := sealIn(); err != nil {
		t.Fatalf("after Warm: %v", err)
	}
}

func TestTheCacheIsBoundedAndExpires(t *testing.T) {
	w := newWorld(t, func(c *crypt.Config) { c.CacheOrgs, c.CacheTTL = 1, time.Minute })
	w.provision(w.a)
	w.provision(w.b)
	col := w.column("token_sealed")
	w.seal(w.svc, w.a, col, uuid.New(), "a")
	w.seal(w.svc, w.b, col, uuid.New(), "b")
	if n := w.svc.CachedOrganizations(); n != 1 {
		t.Fatalf("a cache of one Organization holds %d", n)
	}
	before := w.store.lists.Load()
	for range 50 {
		w.seal(w.svc, w.b, col, uuid.New(), "again")
	}
	if reads := w.store.lists.Load() - before; reads != 0 {
		t.Fatalf("50 seals for a cached Organization read the store %d times", reads)
	}
	w.clock.Advance(2 * time.Minute)
	w.seal(w.svc, w.b, col, uuid.New(), "after the expiry")
	if reads := w.store.lists.Load() - before; reads != 1 {
		t.Fatalf("an expired entry was read %d times, want 1", reads)
	}
	w.svc.Forget(w.b.Organization().ID())
	if n := w.svc.CachedOrganizations(); n != 0 {
		t.Fatalf("Forget left %d", n)
	}
}

func TestManySealsAtOnceShareOneRead(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col := w.column("token_sealed")
	w.svc.Forget(w.a.Organization().ID())
	before := w.store.lists.Load()
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		for range 500 {
			if _, serr := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("v")); serr != nil {
				return serr
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if reads := w.store.lists.Load() - before; reads != 1 {
		t.Fatalf("500 seals read the store %d times: the work must not grow with the number of values", reads)
	}
}

// blindWorld is a world with both Organizations provisioned, a blind column, and a function that makes the index of a value.
func blindWorld(t *testing.T) (*world, crypt.Column, func(scope tenancy.Scope, c crypt.Column, v string) []byte) {
	t.Helper()
	w := newWorld(t, nil)
	w.provision(w.a)
	w.provision(w.b)
	col, err := crypt.BlindColumn("kernel.org_example", "email_bidx")
	if err != nil {
		t.Fatal(err)
	}
	blind := func(scope tenancy.Scope, c crypt.Column, v string) []byte {
		var out []byte
		if berr := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (e error) {
			out, e = w.svc.Blind(ctx, tx, scope, c, []byte(v))
			return e
		}); berr != nil {
			t.Fatal(berr)
		}
		return out
	}
	return w, col, blind
}

func TestBlindIndexesAreEqualForEqualValuesInOneColumnOfOneOrganization(t *testing.T) {
	w, col, blind := blindWorld(t)
	other, err := crypt.BlindColumn("kernel.org_example", "name_bidx")
	if err != nil {
		t.Fatal(err)
	}
	x := blind(w.a, col, "a@example.test")
	if len(x) != crypt.BlindLen || x[0] != 1 {
		t.Fatalf("a blind index is %d bytes, version byte %d", len(x), x[0])
	}
	if !crypt.EqualBlind(x, blind(w.a, col, "a@example.test")) {
		t.Error("equal values gave different indexes")
	}
	for name, y := range map[string][]byte{
		"another value":        blind(w.a, col, "b@example.test"),
		"another column":       blind(w.a, other, "a@example.test"),
		"another Organization": blind(w.b, col, "a@example.test"),
	} {
		if crypt.EqualBlind(x, y) {
			t.Errorf("%s gave the same index", name)
		}
	}
	if bytes.Contains(x, []byte("example")) || crypt.EqualBlind(x, x[:10]) {
		t.Error("an index shows the value, or a short one compared equal")
	}
}

func TestALookupAfterTheIndexKeyRotatesTriesBothVersions(t *testing.T) {
	w, col, blind := blindWorld(t)
	x := blind(w.a, col, "a@example.test")
	if err := w.svc.Rotate(t.Context(), w.a, crypt.PurposeIndex); err != nil {
		t.Fatal(err)
	}
	var candidates [][]byte
	if err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) (e error) {
		candidates, e = w.svc.BlindCandidates(ctx, tx, w.a, col, []byte("a@example.test"))
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 2 || candidates[0][0] != 2 || !crypt.EqualBlind(candidates[1], x) {
		t.Fatalf("after the index key was rotated a lookup must try both versions: %d candidates", len(candidates))
	}
	if _, err := w.svc.Blind(t.Context(), nil, w.a, w.column("email_sealed"), []byte("x")); !errors.Is(err, crypt.ErrInvalid) {
		t.Errorf("a sealed column was used for a blind index: %v", err)
	}
}

func TestOneOrganizationCannotReadAnothersKeyRows(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	w.provision(w.b)
	var seen []crypt.KeyRecord
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) (err error) {
		seen, err = w.store.KeyStore.List(ctx, tx, w.b.Organization().ID())
		return err
	})
	if err != nil || len(seen) != 0 {
		t.Fatalf("Organization A, asking for B's keys, saw %d rows, %v", len(seen), err)
	}
	var own []crypt.KeyRecord
	if err = w.in(w.a, func(ctx context.Context, tx tenancy.Tx) (e error) {
		own, e = w.store.KeyStore.List(ctx, tx, w.a.Organization().ID())
		return e
	}); err != nil || len(own) != 2 {
		t.Fatalf("A's own keys: %d rows, %v", len(own), err)
	}
	for _, rec := range own {
		if rec.Wrapped.IsZero() || bytes.Contains(rec.Wrapped.Bytes(), keyBytes(1)) || rec.Ref != "kek-1" {
			t.Errorf("a stored key is not wrapped under kek-1: %v", rec)
		}
	}
}

func TestNeitherAnErrorNorALogLineCarriesAKeyOrAPlaintext(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, marker)
	var texts []string
	record := func(err error) {
		if err != nil {
			texts = append(texts, testlib.ErrorText(err))
		}
	}
	_, err := w.open(w.svc, w.a, col, uuid.New(), sealed)
	record(err)
	_, err = w.open(w.svc, w.b, col, row, sealed)
	record(err)
	record(w.svc.Rotate(t.Context(), w.a, crypt.PurposeData))
	record(w.svc.Shred(t.Context(), w.a))
	_, err = w.open(w.build(), w.a, col, row, sealed)
	record(err)
	_, err = crypt.ParseSealed([]byte(marker))
	record(err)
	w.ring.Revoke("kek-1")
	_, err = w.ring.Unwrap(t.Context(), "kek-1", []byte(marker), nil)
	record(err)
	_, err = w.ring.Unwrap(t.Context(), "nowhere", []byte(marker), nil)
	record(err)
	if len(texts) < 6 {
		t.Fatalf("only %d errors were produced", len(texts))
	}
	secrets := []string{marker, string(keyBytes(1)), string(keyBytes(77))}
	for _, v := range [][]byte{keyBytes(1), keyBytes(77)} {
		secrets = append(secrets, string(v[:8]))
	}
	all := w.logs.String() + "\n" + strings.Join(texts, "\n")
	for _, s := range secrets {
		if strings.Contains(all, s) {
			t.Errorf("a secret reached an error or a log line: %q", s)
		}
	}
	if !strings.Contains(w.logs.String(), "crypt: key made") || !strings.Contains(w.logs.String(), "crypt: keys destroyed") {
		t.Errorf("the service logged nothing of what it did:\n%s", w.logs.String())
	}
}

func TestAServiceNeedsWhatItWorksWith(t *testing.T) {
	for _, c := range []crypt.Config{{}, {Provider: &crypt.Keyring{}}, {Provider: &crypt.Keyring{}, Store: keystore.New()}, {Provider: &crypt.Keyring{}, Store: keystore.New(), Refs: crypt.FixedRef("x")}} {
		if _, err := crypt.New(c); !errors.Is(err, crypt.ErrNotConfigured) {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestSealRefusesWhatItCannotBind(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	col := w.column("token_sealed")
	blind, err := crypt.BlindColumn("kernel.org_example", "x_bidx")
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(ctx context.Context, tx tenancy.Tx) error{
		"no row": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.svc.Seal(ctx, tx, w.a, col, uuid.Nil, nil)
			return e
		},
		"no column": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.svc.Seal(ctx, tx, w.a, crypt.Column{}, uuid.New(), nil)
			return e
		},
		"a blind column": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.svc.Seal(ctx, tx, w.a, blind, uuid.New(), nil)
			return e
		},
		"no scope": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.svc.Seal(ctx, tx, tenancy.Scope{}, col, uuid.New(), nil)
			return e
		},
		"an empty value opened": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.svc.Open(ctx, tx, w.a, col, uuid.New(), crypt.Sealed{})
			return e
		},
		"too large": func(ctx context.Context, tx tenancy.Tx) error {
			_, e := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), make([]byte, crypt.MaxPlaintext+1))
			return e
		},
	}
	for name, fn := range cases {
		err := w.in(w.a, fn)
		if !errors.Is(err, crypt.ErrInvalid) && !errors.Is(err, crypt.ErrTooLarge) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// probeProvider is a provider that notes, for each call, whether the caller holds a transaction open: a call to the key service
// from inside one holds a connection for as long as the service takes to answer.
type probeProvider struct {
	crypt.KeyProvider
	scope  tenancy.Scope
	calls  atomic.Int64
	inside atomic.Int64
	unwrap atomic.Int64
}

func (p *probeProvider) note(ctx context.Context) {
	p.calls.Add(1)
	if errors.Is(tenancy.InOrg(ctx, p.scope, tenancy.Options{ReadOnly: true}, func(context.Context, tenancy.Tx) error { return nil }), tenancy.ErrNested) {
		p.inside.Add(1)
	}
}

func (p *probeProvider) Wrap(ctx context.Context, ref crypt.KeyRef, key, bound []byte) ([]byte, error) {
	p.note(ctx)
	return p.KeyProvider.Wrap(ctx, ref, key, bound)
}

func (p *probeProvider) Unwrap(ctx context.Context, ref crypt.KeyRef, wrapped, bound []byte) ([]byte, error) {
	p.note(ctx)
	p.unwrap.Add(1)
	return p.KeyProvider.Unwrap(ctx, ref, wrapped, bound)
}

func TestTheKeyServiceIsNotCalledFromInsideATransactionByTheLifeCycle(t *testing.T) {
	var probe *probeProvider
	w := newWorld(t, func(c *crypt.Config) {
		probe = &probeProvider{KeyProvider: c.Provider}
		c.Provider = probe
	})
	probe.scope = w.a
	if err := w.svc.Provision(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	if err := w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	w.cfg.Refs = crypt.FixedRef("kek-2")
	if n, err := w.build().Rewrap(t.Context(), w.a); err != nil || n != 3 {
		t.Fatalf("rewrap: %d, %v", n, err)
	}
	if probe.calls.Load() < 6 {
		t.Fatalf("the probe saw %d calls: it is not watching", probe.calls.Load())
	}
	if n := probe.inside.Load(); n != 0 {
		t.Errorf("%d calls to the key service were made inside a transaction", n)
	}
}

// slowProvider answers only when the caller gives up.
type slowProvider struct{ crypt.KeyProvider }

func (slowProvider) Wrap(ctx context.Context, _ crypt.KeyRef, _, _ []byte) ([]byte, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestAKeyServiceThatDoesNotAnswerIsGivenUpOn(t *testing.T) {
	w := newWorld(t, func(c *crypt.Config) {
		c.Provider = slowProvider{c.Provider}
		c.ProviderTimeout = 50 * time.Millisecond
	})
	if err := w.svc.Provision(t.Context(), w.a); !errors.Is(err, crypt.ErrKeyUnavailable) {
		t.Fatalf("a key service that never answers: %v", err)
	}
}

func TestManyTransactionsThatNeedTheSameKeysMakeOneReadAndOneUnwrap(t *testing.T) {
	var probe *probeProvider
	w := newWorld(t, func(c *crypt.Config) {
		probe = &probeProvider{KeyProvider: c.Provider}
		c.Provider = probe
	})
	probe.scope = w.a
	w.provision(w.a)
	w.svc.Forget(w.a.Organization().ID())
	col := w.column("token_sealed")
	reads, unwraps := w.store.lists.Load(), probe.unwrap.Load()
	const workers = 24
	var tasks []*spawn.Task
	for range workers {
		tasks = append(tasks, spawn.Go(t.Context(), "seal", func(ctx context.Context) error {
			return tenancy.InOrg(ctx, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				_, err := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("v"))
				return err
			})
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.store.lists.Load() - reads; n != 1 {
		t.Errorf("%d transactions at once read the keys %d times, want 1", workers, n)
	}
	if n := probe.unwrap.Load() - unwraps; n != 1 {
		t.Errorf("%d transactions at once asked the key service %d times, want 1", workers, n)
	}
}

func TestARefreshReadsTheStoreAndAsksTheKeyServiceOnlyForWhatChangedOrOnceATTL(t *testing.T) {
	var probe *probeProvider
	w := newWorld(t, func(c *crypt.Config) {
		probe = &probeProvider{KeyProvider: c.Provider}
		c.Provider = probe
		c.CacheTTL = time.Minute
	})
	probe.scope = w.a
	w.provision(w.a)
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(w.svc, w.a, col, row, "warm")
	forged := sealed.Bytes()
	forged[5] = 99 // a version nobody made: opening it makes the service read the store again
	unknown, err := crypt.ParseSealed(forged)
	if err != nil {
		t.Fatal(err)
	}
	reads, unwraps := w.store.lists.Load(), probe.unwrap.Load()
	for range 20 {
		w.clock.Advance(2 * time.Second) // twenty reads of the store within one TTL of the unwrap
		if _, oerr := w.open(w.svc, w.a, col, row, unknown); oerr == nil {
			t.Fatal("a value of a version nobody made opened")
		}
		w.seal(w.svc, w.a, col, uuid.New(), "again")
	}
	if n := w.store.lists.Load() - reads; n != 20 {
		t.Fatalf("20 values of an unknown version read the store %d times", n)
	}
	if n := probe.unwrap.Load() - unwraps; n != 0 {
		t.Fatalf("20 reads of keys that did not change, within a TTL, asked the key service %d times", n)
	}
	w.clock.Advance(time.Minute)
	w.seal(w.svc, w.a, col, uuid.New(), "a TTL after the unwrap")
	if n := probe.unwrap.Load() - unwraps; n != 1 {
		t.Fatalf("a TTL after the unwrap the key service was asked %d times, want 1", n)
	}
	if err = w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	unwraps = probe.unwrap.Load()
	w.seal(w.svc, w.a, col, uuid.New(), "after the rotation")
	if n := probe.unwrap.Load() - unwraps; n != 1 {
		t.Fatalf("a rotation cost %d calls to the key service, want 1 for the new key", n)
	}
}

func TestEntriesExpireAtDifferentMomentsWithinTheLastTenthOfTheTTL(t *testing.T) {
	w := newWorld(t, func(c *crypt.Config) { c.CacheTTL = 100 * time.Second })
	w.provision(w.a)
	col := w.column("token_sealed")
	w.seal(w.svc, w.a, col, uuid.New(), "warm")
	reads := w.store.lists.Load()
	w.clock.Advance(89 * time.Second)
	w.seal(w.svc, w.a, col, uuid.New(), "before the earliest expiry")
	if n := w.store.lists.Load() - reads; n != 0 {
		t.Fatalf("an entry expired at 89%% of its TTL (%d reads)", n)
	}
	w.clock.Advance(12 * time.Second)
	w.seal(w.svc, w.a, col, uuid.New(), "after the latest expiry")
	if n := w.store.lists.Load() - reads; n != 1 {
		t.Fatalf("an entry outlived its TTL (%d reads)", n)
	}
}

func TestAtMostOneOfManyRotationsAtOnceMakesEachVersion(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	const workers = 8
	var tasks []*spawn.Task
	var done, conflicts atomic.Int64
	for range workers {
		svc := w.build()
		tasks = append(tasks, spawn.Go(t.Context(), "rotate", func(ctx context.Context) error {
			switch err := svc.Rotate(ctx, w.a, crypt.PurposeData); {
			case err == nil:
				done.Add(1)
			case errors.Is(err, crypt.ErrConflict):
				conflicts.Add(1)
			default:
				return err
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if done.Load() < 1 || done.Load()+conflicts.Load() != workers {
		t.Fatalf("%d rotated and %d were told of a conflict, of %d", done.Load(), conflicts.Load(), workers)
	}
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(w.build(), w.a, col, row, marker)
	if want := 1 + done.Load(); int64(sealed.KeyVersion()) != want {
		t.Fatalf("the active version is %d after %d successful rotations, want %d", sealed.KeyVersion(), done.Load(), want)
	}
}

// Another server learns of an explicit shred when its copy of the keys expires: at most the TTL.
func TestAnotherServerRefusesAShreddedOrganizationAfterTheTTLAtMost(t *testing.T) {
	w := newWorld(t, func(c *crypt.Config) { c.CacheTTL = time.Minute })
	w.provision(w.a)
	other := w.build() // a second server on the same database
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(other, w.a, col, row, marker)
	if err := w.svc.Shred(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	if _, err := w.open(other, w.a, col, row, sealed); err != nil {
		t.Fatalf("the other server cannot know yet: %v", err)
	}
	w.clock.Advance(time.Minute + time.Second)
	if _, err := w.open(other, w.a, col, row, sealed); !errors.Is(err, crypt.ErrDestroyed) {
		t.Fatalf("after the TTL the other server still opened a value of a shredded Organization: %v", err)
	}
}

// When an Organization is deleted, every server stops serving it with the state each transaction checks anyway: a warm copy of its
// keys on another server is of no use, and the sweep removes the key rows first.
func TestAnotherServerStopsSealingForAnOrganizationThatIsBeingDeletedAtOnce(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	other := w.build()
	col, row := w.column("token_sealed"), uuid.New()
	sealed := w.seal(other, w.a, col, row, marker) // the other server holds the keys in memory now
	id := w.a.Organization().ID()
	if _, err := w.cell.Suspend(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	err := w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		_, serr := other.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x"))
		return serr
	})
	if err == nil {
		t.Error("a value was sealed for a suspended Organization")
	}
	if _, err = w.cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err = w.open(other, w.a, col, row, sealed); err == nil {
		t.Fatal("the other server opened a value of an Organization that is being deleted, from its warm copy of the keys")
	}
	done, err := wall.SweepBatches(t.Context(), w.cell, id, 1)
	if err != nil || done {
		t.Fatalf("one batch of the sweep: done %v, %v", done, err)
	}
}

// after is a participant that looks at the keys when its turn comes.
type after struct {
	store crypt.KeyStore
	seen  []crypt.KeyRecord
}

func (*after) Name() string                                { return "after" }
func (*after) Refuse(context.Context, tenancy.Scope) error { return nil }
func (a *after) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	err := e.InOrg(ctx, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		a.seen, err = a.store.List(ctx, tx, e.Organization())
		return err
	})
	return true, err
}

// The keys are a participant of the deletion, listed first: they are destroyed before the next participant, and before the sweep
// deletes a row.
func TestTheKeysAreDestroyedBeforeAnythingElseOfADeletedOrganizationIsErased(t *testing.T) {
	ring, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{"kek-1": keyBytes(1)})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef("kek-1"), Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))})
	if err != nil {
		t.Fatal(err)
	}
	watcher := &after{store: keystore.New()}
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{svc.Participant(), watcher}})
	scope := wall.NewOrganization(t, cell, "org-gone")
	if err = svc.Provision(t.Context(), scope); err != nil {
		t.Fatal(err)
	}
	id := scope.Organization().ID()
	if _, err = cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if _, err = wall.SweepBatches(t.Context(), cell, id, 1); err != nil {
		t.Fatal(err)
	}
	if len(watcher.seen) != 2 {
		t.Fatalf("the next participant saw %d key records, want the 2 that were made", len(watcher.seen))
	}
	for _, r := range watcher.seen {
		if r.State != crypt.StateDestroyed || !r.Wrapped.IsZero() {
			t.Fatalf("a key was still there when the next participant looked: %v", r.State)
		}
	}
}

// The keys go first, and the composition cannot say otherwise: a cell whose list puts the key participant anywhere but first is
// refused when it is made.
func TestACellWithTheKeyParticipantAnywhereButFirstIsRefused(t *testing.T) {
	svc, err := crypt.New(crypt.Config{Provider: &crypt.Keyring{}, Store: keystore.New(), Refs: crypt.FixedRef("kek-1"), Clock: clock.NewFake(time.Unix(0, 0))})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		parts []tenancy.Participant
		ok    bool
	}{
		"first":  {[]tenancy.Participant{svc.Participant(), &after{}}, true},
		"second": {[]tenancy.Participant{&after{}, svc.Participant()}, false},
		// a decorator around it (to log, to count) keeps its name, and is held to its place by it
		"wrapped, second": {[]tenancy.Participant{&after{}, struct{ tenancy.Participant }{svc.Participant()}}, false},
	} {
		if refused := wall.RefusesParticipants(t, c.parts); refused == c.ok {
			t.Errorf("%s: refused %v", name, refused)
		}
	}
}

// WarmIn reads the keys of the Organization inside a transaction that is already open (Warm opens one of its own, which a unit of work cannot
// nest), so that what is sealed or opened afterwards, in any transaction, finds them in the cache and calls no key provider.
func TestWarmInCachesTheKeysFromInsideAnOpenTransaction(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	w.clock.Advance(time.Hour)
	if err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.WarmIn(ctx, tx, w.a)
	}); err != nil {
		t.Fatal(err)
	}
	col := w.column("token_sealed")
	if err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x"))
		return err
	}); err != nil {
		t.Fatalf("a seal after the keys were warmed from inside a transaction: %v", err)
	}
}

// Warm leaves the keys at least half a TTL to live, so that a snapshot transaction begun just after it can seal and open for that
// long; an entry with less left is read again.
func TestWarmLeavesAtLeastHalfATTL(t *testing.T) {
	const ttl = time.Minute
	w := newWorld(t, func(c *crypt.Config) { c.CacheTTL = ttl })
	w.provision(w.a)
	if err := w.svc.Warm(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(ttl - 10*time.Second)
	if err := w.svc.Warm(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	col := w.column("token_sealed")
	err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
		for range 2 {
			if _, err := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x")); err != nil {
				return err
			}
			w.clock.Advance(ttl/2 - time.Second)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("a snapshot transaction begun just after Warm: %v", err)
	}
}

// Warm unwraps the keys in use (the active one of each purpose), not every retired version once a TTL.
func TestWarmUnwrapsOnlyTheActiveKeys(t *testing.T) {
	const ttl = time.Minute
	var probe *probeProvider
	w := newWorld(t, func(c *crypt.Config) {
		probe = &probeProvider{KeyProvider: c.Provider}
		c.Provider, c.CacheTTL = probe, ttl
	})
	probe.scope = w.a
	w.provision(w.a)
	for range 3 {
		if err := w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
			t.Fatal(err)
		}
	}
	for round := range 3 {
		w.clock.Advance(ttl + time.Second)
		before := probe.unwrap.Load()
		if err := w.svc.Warm(t.Context(), w.a); err != nil {
			t.Fatal(err)
		}
		if n := probe.unwrap.Load() - before; n != 2 {
			t.Errorf("round %d: Warm unwrapped %d keys, want the 2 active ones", round, n)
		}
	}
}

// hungProvider holds every unwrap until it is let go, whatever its caller's context says, as a key service that does not answer
// and does not let go of the connection would.
type hungProvider struct {
	crypt.KeyProvider
	entered chan struct{}
	release chan struct{}
	done    atomic.Bool
}

func (h *hungProvider) Unwrap(ctx context.Context, ref crypt.KeyRef, wrapped, bound []byte) ([]byte, error) {
	select {
	case h.entered <- struct{}{}:
	default:
	}
	<-h.release
	h.done.Store(true)
	return h.KeyProvider.Unwrap(ctx, ref, wrapped, bound)
}

// A caller that waits behind another's call to a key service that does not answer gives up when its own context ends: callers do
// not queue behind a hung key service without limit.
func TestACallerWaitingBehindAHungKeyServiceGivesUpWithItsContext(t *testing.T) {
	hung := &hungProvider{entered: make(chan struct{}, 1), release: make(chan struct{})}
	w := newWorld(t, func(c *crypt.Config) {
		hung.KeyProvider = c.Provider
		c.Provider = hung
	})
	w.provision(w.a)
	col := w.column("token_sealed")
	first := make(chan error, 1)
	go func() {
		first <- w.in(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x"))
			return err
		})
	}()
	<-hung.entered
	ctx, cancel := context.WithCancel(t.Context())
	err := tenancy.InOrg(ctx, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		cancel()
		_, err := w.svc.Seal(ctx, tx, w.a, col, uuid.New(), []byte("x"))
		return err
	})
	stillHung := !hung.done.Load()
	close(hung.release)
	if ferr := <-first; ferr != nil {
		t.Fatalf("the first caller: %v", ferr)
	}
	if !stillHung || !errors.Is(err, context.Canceled) {
		t.Fatalf("the caller behind it returned %v, with the key service still hung: %v", err, stillHung)
	}
}

// advancingStore moves the clock while it reads, as a slow read does.
type advancingStore struct {
	crypt.KeyStore
	clock *clock.Fake
	by    time.Duration
	lists atomic.Int64
}

func (s *advancingStore) List(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]crypt.KeyRecord, error) {
	s.lists.Add(1)
	recs, err := s.KeyStore.List(ctx, tx, org)
	s.clock.Advance(s.by)
	return recs, err
}

// The life of the keys in memory is counted from before the read that filled it: a read that took long does not stretch it past a
// TTL from the moment the read began.
func TestTheLifeOfTheKeysIsCountedFromBeforeTheirRead(t *testing.T) {
	const ttl = time.Minute
	var store *advancingStore
	w := newWorld(t, func(c *crypt.Config) {
		store = &advancingStore{KeyStore: c.Store, by: 50 * time.Second}
		c.Store, c.CacheTTL = store, ttl
	})
	store.clock = w.clock
	w.provision(w.a)
	col := w.column("token_sealed")
	w.svc.Forget(w.a.Organization().ID())
	before := store.lists.Load()
	w.seal(w.svc, w.a, col, uuid.New(), "x") // reads, and the read takes 50 s
	w.clock.Advance(11 * time.Second)        // 61 s after the read began, 11 s after it ended
	w.seal(w.svc, w.a, col, uuid.New(), "x")
	if n := store.lists.Load() - before; n != 2 {
		t.Fatalf("%d reads of the store, want 2: the keys outlived a TTL from the start of their read", n)
	}
}

// A MAC is the Organization's keyed answer for one use of the key: the same parts give the same MAC, any other part, label, Organization or
// blind index does not, and a MAC cut short or of another version is not one.
func TestAMACIsOfOneUseOneOrganizationAndTheWholePartsAndIsNeverABlindIndex(t *testing.T) {
	w, col, blind := blindWorld(t)
	mac := func(scope tenancy.Scope, label string, parts ...string) []byte {
		t.Helper()
		var out []byte
		if err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (e error) {
			var bs [][]byte
			for _, p := range parts {
				bs = append(bs, []byte(p))
			}
			out, e = w.svc.MAC(ctx, tx, scope, label, bs...)
			return e
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	check := func(scope tenancy.Scope, label string, got []byte, parts ...string) bool {
		t.Helper()
		var ok bool
		if err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (e error) {
			var bs [][]byte
			for _, p := range parts {
				bs = append(bs, []byte(p))
			}
			ok, e = w.svc.CheckMAC(ctx, tx, scope, label, got, bs...)
			return e
		}); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	x := mac(w.a, "launchway/item-read/v1", "a", "bc")
	if len(x) != crypt.MACLen || x[0] != 1 || !check(w.a, "launchway/item-read/v1", x, "a", "bc") {
		t.Fatalf("a MAC is %d bytes, version %d, and checks against its own parts", len(x), x[0])
	}
	for name, ok := range map[string]bool{
		"other parts":                   check(w.a, "launchway/item-read/v1", x, "ab", "c"),
		"another part":                  check(w.a, "launchway/item-read/v1", x, "a", "bd"),
		"another label":                 check(w.a, "launchway/other/v1", x, "a", "bc"),
		"another Organization":          check(w.b, "launchway/item-read/v1", x, "a", "bc"),
		"a MAC cut short":               check(w.a, "launchway/item-read/v1", x[:crypt.MACLen-1], "a", "bc"),
		"a MAC of a version nobody had": check(w.a, "launchway/item-read/v1", append([]byte{9}, x[1:]...), "a", "bc"),
	} {
		if ok {
			t.Errorf("%s was taken for the MAC", name)
		}
	}
	// Domain separation: a blind index of the same bytes is not this MAC, and this MAC is not that blind index.
	b := blind(w.a, col, "a")
	if crypt.EqualBlind(b, x) || check(w.a, "launchway/item-read/v1", b, "a") {
		t.Error("a blind index and a MAC were confused")
	}
	if _, err := w.svc.MAC(t.Context(), nil, w.a, "Bad Label"); !errors.Is(err, crypt.ErrInvalid) {
		t.Errorf("a label that is not one: %v", err)
	}
}
