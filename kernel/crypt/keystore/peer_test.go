package keystore_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// peerDirectory is two servers of one installation and the door to its directory.
func peerDirectory(t *testing.T) (a, b *crypt.Service, door crypt.GlobalDoor) {
	t.Helper()
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "keys-peer")
	ring, clk := crypttest.Ring(t), clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	server := func() *crypt.Service {
		return crypttest.NewWith(t, ring, clk, func(c *crypt.Config) { c.Directory = keystore.NewDirectory() })
	}
	return server(), server(), func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, fn)
	}
}

func derived(t *testing.T, s *crypt.Service, door crypt.GlobalDoor) []crypt.Derived {
	t.Helper()
	var out []crypt.Derived
	err := door(t.Context(), func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = s.DirectoryDerived(ctx, tx, "a label")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A server that has the directory's keys in memory, without a peer key, reads them again when it finds another server has made one.
func TestAPeerKeyAnotherServerMadeIsUsedAtOnce(t *testing.T) {
	a, b, door := peerDirectory(t)
	if err := a.ProvisionDirectory(t.Context(), door, door); err != nil {
		t.Fatal(err)
	}
	err := door(t.Context(), func(ctx context.Context, tx tenancy.Tx) error {
		_, err := a.DirectoryDerived(ctx, tx, "a label") // reads the keys into memory: there is no peer key yet
		if err == nil {
			t.Error("a secret with no peer key")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []*crypt.Service{b, a} {
		if err = s.ProvisionPeerKey(t.Context(), door, door); err != nil {
			t.Fatal(err)
		}
	}
	if x, y := derived(t, a, door), derived(t, b, door); len(x) != 1 || x[0] != y[0] {
		t.Errorf("the two servers have %d and %d secrets", len(x), len(y))
	}
}

// Rotating the peer key gives a new secret and still accepts the one before it; after a second rotation the first is gone.
func TestRotatingThePeerKeyTwiceEndsTheFirstSecret(t *testing.T) {
	a, _, door := peerDirectory(t)
	if err := a.ProvisionPeerKey(t.Context(), door, door); err != nil {
		t.Fatal(err)
	}
	first := derived(t, a, door)[0]
	for want := uint32(2); want <= 3; want++ {
		if want > 2 {
			if _, err := a.RotatePeerKey(t.Context(), door, door, false); !errors.Is(err, crypt.ErrRestartFirst) {
				t.Errorf("a second rotation that was not told the servers restarted: %v", err)
			}
		}
		made, err := a.RotatePeerKey(t.Context(), door, door, want > 2)
		if err != nil || made != want {
			t.Fatalf("rotated to %d: %v", made, err)
		}
		got := derived(t, a, door)
		if len(got) != 2 || got[0].Version != want || got[1].Version != want-1 || (want == 2) != (got[1] == first) {
			t.Errorf("after the rotation to %d the versions are %d secrets", want, len(got))
		}
	}
}

// After the keys of the directory are rewrapped, a server that no longer has the old root key derives the same secret and opens
// what was sealed for the directory.
func TestTheDirectorysKeysMoveToAnotherRootKey(t *testing.T) {
	cell := wall.NewCell(t)
	scope := wall.NewOrganization(t, cell, "keys-rewrap")
	door := func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, fn)
	}
	old, fresh := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 32)
	server := func(ref crypt.KeyRef, keys map[crypt.KeyRef][]byte) *crypt.Service {
		ring, err := crypt.NewKeyring(keys)
		if err != nil {
			t.Fatal(err)
		}
		return crypttest.NewWith(t, ring, clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), func(c *crypt.Config) {
			c.Directory, c.Refs = keystore.NewDirectory(), crypt.FixedRef(ref)
		})
	}
	before := server("old", map[crypt.KeyRef][]byte{"old": old})
	for _, provision := range []func(context.Context, crypt.GlobalDoor, crypt.GlobalDoor) error{before.ProvisionDirectory, before.ProvisionPeerKey} {
		if err := provision(t.Context(), door, door); err != nil {
			t.Fatal(err)
		}
	}
	secret := derived(t, before, door)[0]
	both := server("new", map[crypt.KeyRef][]byte{"old": old, "new": fresh})
	for want := 2; want >= 0; want -= 2 {
		if n, err := both.RewrapDirectory(t.Context(), door, moving(door)); err != nil || n != want {
			t.Fatalf("rewrapped %d, %v: want %d", n, err, want)
		}
	}
	after := server("new", map[crypt.KeyRef][]byte{"new": fresh})
	if got := derived(t, after, door)[0]; got != secret {
		t.Error("another secret after the move")
	}
}

// moving is the door of a rewrap: it needs no count of what moves.
func moving(door crypt.GlobalDoor) crypt.MovingDoor {
	return func(ctx context.Context, _ int, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return door(ctx, fn)
	}
}

// A list cut off at the limit would hide the keys that still need the old root key, so it is an error.
func TestMoreKeysThanAListHoldsIsAnError(t *testing.T) {
	a, _, door := peerDirectory(t)
	if err := a.ProvisionPeerKey(t.Context(), door, door); err != nil {
		t.Fatal(err)
	}
	store := keystore.NewDirectory()
	err := door(t.Context(), func(ctx context.Context, tx tenancy.Tx) error {
		recs, err := store.List(ctx, tx)
		if err != nil {
			return err
		}
		next := recs[0]
		for range crypt.MaxKeys {
			if err = store.Retire(ctx, tx, crypt.PurposePeer); err != nil {
				return err
			}
			next.ID, next.Version, next.State = uuid.New(), next.Version+1, crypt.StateActive
			if _, err = store.Insert(ctx, tx, next); err != nil {
				return err
			}
		}
		_, err = store.List(ctx, tx)
		return err
	})
	if !errors.Is(err, crypt.ErrTooManyKeys) {
		t.Errorf("got %v", err)
	}
}
