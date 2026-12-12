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
	key := make([]byte, 32)
	for i := range key {
		key[i] = byte(i*7 + 3)
	}
	ring, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{"test-kek": key})
	if err != nil {
		t.Fatal(err)
	}
	svc, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef("test-kek"), Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))})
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
