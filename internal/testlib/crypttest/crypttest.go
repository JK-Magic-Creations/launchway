// Package crypttest makes the key service for the tests of the parts that seal what they store. It is apart from testlib so that
// testlib, which the tests of the tenancy part use, does not import the key service (which imports the tenancy part).
package crypttest

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// New makes a key service on a keyring of one key and the database store, with a clock that does not move.
func New(t testing.TB) *crypt.Service {
	t.Helper()
	return NewWith(t, Ring(t), clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
}

// Ring is the keyring every service of these helpers uses: services made from it, on the same database, are servers of one cell.
func Ring(t testing.TB) *crypt.Keyring {
	t.Helper()
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*7 + 3)
	}
	ring, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{Ref: key})
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

// Ref is the reference of the one key-encryption key of Ring.
const Ref crypt.KeyRef = "test-kek"

// NewWith makes a key service on the database store with the provider and the clock given: a second server, a key service that
// fails, a clock the test moves. tune changes the rest of the configuration (a shorter timeout for a key service that hangs).
func NewWith(t testing.TB, provider crypt.KeyProvider, c clock.Clock, tune ...func(*crypt.Config)) *crypt.Service {
	t.Helper()
	cfg := crypt.Config{Provider: provider, Store: keystore.New(), Refs: crypt.FixedRef(Ref), Clock: c}
	for _, f := range tune {
		f(&cfg)
	}
	svc, err := crypt.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

// Sealer is what the kit gives a module that declared the columns, each as its table and its name: for a module's tests, which make their own work
// and import nothing of the key service.
func Sealer(t testing.TB, svc *crypt.Service, columns ...[2]string) *sealer.Units {
	t.Helper()
	declared := make([]crypt.Column, 0, len(columns))
	for _, c := range columns {
		col, err := crypt.SealedColumn(c[0], c[1])
		if err != nil {
			t.Fatal(err)
		}
		declared = append(declared, col)
	}
	return sealer.For(svc, declared...)
}

// CacheTTL is how long the keys of an Organization are trusted before the store is read again.
const CacheTTL = crypt.DefaultCacheTTL

// NewHeld is a key service whose provider calls hold, first, with the context of the call: a test makes the provider wait there, as a key
// service that answers slowly does. The clock it answers is the key service's own, which the test moves to make the keys in memory old.
func NewHeld(t testing.TB, hold func(ctx context.Context)) (*crypt.Service, *clock.Fake) {
	t.Helper()
	c := clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	return NewWith(t, heldProvider{KeyProvider: Ring(t), hold: hold}, c), c
}

// heldProvider calls the hook before each call to the keyring.
type heldProvider struct {
	crypt.KeyProvider
	hold func(ctx context.Context)
}

func (p heldProvider) Wrap(ctx context.Context, ref crypt.KeyRef, dataKey, bound []byte) ([]byte, error) {
	p.hold(ctx)
	return p.KeyProvider.Wrap(ctx, ref, dataKey, bound)
}

func (p heldProvider) Unwrap(ctx context.Context, ref crypt.KeyRef, wrapped, bound []byte) ([]byte, error) {
	p.hold(ctx)
	return p.KeyProvider.Unwrap(ctx, ref, wrapped, bound)
}

// Provision gives the Organization its keys.
func Provision(t testing.TB, svc *crypt.Service, scope tenancy.Scope) {
	t.Helper()
	if err := svc.Provision(t.Context(), scope); err != nil {
		t.Fatal(err)
	}
}

// Envelope is a value of the shape of a sealed one, for a call that writes a sealed column without sealing (the wall suite's
// calls): it opens under no key. The shape is fixed, so the parse cannot fail; if it did, the column's own check would refuse the
// write and the calling test would say so.
func Envelope() crypt.Sealed {
	b := make([]byte, crypt.MinSealedBytes)
	b[0], b[1], b[5] = 1, 1, 1
	s, err := crypt.ParseSealed(b)
	if err != nil {
		return crypt.Sealed{}
	}
	return s
}
