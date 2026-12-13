// Package crypttest makes the key service for the tests of the parts that seal what they store. It is apart from testlib so that
// testlib, which the tests of the tenancy part use, does not import the key service (which imports the tenancy part).
package crypttest

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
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
