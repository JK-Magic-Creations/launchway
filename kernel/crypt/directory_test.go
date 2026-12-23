package crypt_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// door is the way to the directory the identity part hands the key service.
func (w *world) door(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return tenancy.InOrg(ctx, w.a, tenancy.Options{}, fn)
}

func (w *world) throughDoor(fn func(ctx context.Context, tx tenancy.Tx) error) error {
	return w.door(w.t.Context(), fn)
}

// A key service that was given no directory seals, opens and makes nothing for it.
func TestAKeyServiceWithNoDirectoryDoesNothingForIt(t *testing.T) {
	w := newWorld(t, nil)
	col := w.column("token_sealed")
	_, rotated := w.svc.RotatePeerKey(t.Context(), w.door, w.door, false)
	asked := map[string]error{
		"provision": w.svc.ProvisionDirectory(t.Context(), w.door, w.door),
		"peer key":  w.svc.ProvisionPeerKey(t.Context(), w.door, w.door),
		"rotate":    rotated,
	}
	asked["derive"] = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.DirectoryDerived(ctx, tx, "a label")
		return err
	})
	asked["seal"] = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.SealDirectory(ctx, tx, col, uuid.New(), []byte("x"))
		return err
	})
	asked["open"] = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.OpenDirectory(ctx, tx, col, uuid.New(), crypt.Sealed{})
		return err
	})
	for name, err := range asked {
		if !errors.Is(err, crypt.ErrNotConfigured) {
			t.Errorf("%s with no directory: %v", name, err)
		}
	}
}

// A value of the directory opens for its own column and row alone, and for no Organization; without the directory's key nothing is
// sealed.
func TestADirectoryValueOpensOnlyWhereItWasSealed(t *testing.T) {
	w := newWorld(t, func(c *crypt.Config) { c.Directory = keystore.NewDirectory() })
	w.provision(w.a)
	col, other, row := w.column("token_sealed"), w.column("other_sealed"), uuid.New()
	seal := func() (sealed crypt.Sealed, err error) {
		err = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) (serr error) {
			sealed, serr = w.svc.SealDirectory(ctx, tx, col, row, []byte(marker))
			return serr
		})
		return sealed, err
	}
	if _, err := seal(); !errors.Is(err, crypt.ErrNoKey) {
		t.Fatalf("sealed with no key: %v", err)
	}
	for range 2 { // again: it finds its own key
		if err := w.svc.ProvisionDirectory(t.Context(), w.door, w.door); err != nil {
			t.Fatal(err)
		}
	}
	sealed, sealErr := seal()
	if sealErr != nil {
		t.Fatal(sealErr)
	}
	open := func(c crypt.Column, r uuid.UUID, s crypt.Sealed) (got []byte, err error) {
		err = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) (oerr error) {
			got, oerr = w.svc.OpenDirectory(ctx, tx, c, r, s)
			return oerr
		})
		return got, err
	}
	if got, err := open(col, row, sealed); err != nil || string(got) != marker {
		t.Fatalf("the value did not open where it belongs: %q, %v", got, err)
	}
	if got, err := open(col, uuid.New(), sealed); !errors.Is(err, crypt.ErrCannotOpen) || got != nil {
		t.Errorf("another row: %q, %v", got, err)
	}
	if got, err := open(other, row, sealed); !errors.Is(err, crypt.ErrCannotOpen) || got != nil {
		t.Errorf("another column: %q, %v", got, err)
	}
	if got, err := w.open(w.svc, w.a, col, row, sealed); err == nil || got != nil {
		t.Errorf("an Organization opened a value of the directory: %q", got)
	}
	w.refusesNothingSealedAndTooMuch(col, row)
}

func (w *world) refusesNothingSealedAndTooMuch(col crypt.Column, row uuid.UUID) {
	w.t.Helper()
	err := w.throughDoor(func(ctx context.Context, tx tenancy.Tx) error {
		_, oerr := w.svc.OpenDirectory(ctx, tx, col, row, crypt.Sealed{})
		return oerr
	})
	if !errors.Is(err, crypt.ErrInvalid) {
		w.t.Errorf("nothing sealed: %v", err)
	}
	err = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) error {
		_, serr := w.svc.SealDirectory(ctx, tx, col, row, make([]byte, crypt.MaxPlaintext+1))
		return serr
	})
	if !errors.Is(err, crypt.ErrTooLarge) {
		w.t.Errorf("more than a value may be: %v", err)
	}
}

func refusesBeforeThereIsAPeerKey(t *testing.T, derive func(label string) ([]crypt.Derived, error)) {
	t.Helper()
	if out, err := derive("a label"); !errors.Is(err, crypt.ErrNoKey) || out != nil {
		t.Errorf("a secret with no peer key: %d, %v", len(out), err)
	}
	if _, err := derive(""); !errors.Is(err, crypt.ErrInvalid) {
		t.Errorf("a secret for no purpose: %v", err)
	}
}

// Nothing is derived before there is a peer key or for no purpose, and a key that was rotated is not rotated again until the servers
// are said to have started since.
func TestThePeerKeyIsDerivedFromAndRotatedOnlyWithCare(t *testing.T) {
	w := newWorld(t, func(c *crypt.Config) { c.Directory = keystore.NewDirectory() })
	derive := func(label string) (out []crypt.Derived, err error) {
		err = w.throughDoor(func(ctx context.Context, tx tenancy.Tx) (derr error) {
			out, derr = w.svc.DirectoryDerived(ctx, tx, label)
			return derr
		})
		return out, err
	}
	if err := w.svc.ProvisionDirectory(t.Context(), w.door, w.door); err != nil {
		t.Fatal(err)
	}
	refusesBeforeThereIsAPeerKey(t, derive)
	if err := w.svc.ProvisionPeerKey(t.Context(), w.door, w.door); err != nil {
		t.Fatal(err)
	}
	first, err := derive("a label")
	if err != nil || len(first) != 1 {
		t.Fatalf("one secret: %d, %v", len(first), err)
	}
	if other, oerr := derive("another label"); oerr != nil || other[0].Secret == first[0].Secret {
		t.Errorf("two purposes have one secret: %v", oerr)
	}
	if v, rerr := w.svc.RotatePeerKey(t.Context(), w.door, w.door, false); rerr != nil || v != 2 {
		t.Fatalf("the first rotation: %d, %v", v, rerr)
	}
	if _, rerr := w.svc.RotatePeerKey(t.Context(), w.door, w.door, false); !errors.Is(rerr, crypt.ErrRestartFirst) {
		t.Errorf("a second rotation that was not told of a restart: %v", rerr)
	}
	after, err := derive("a label")
	if err != nil || len(after) != 2 || after[0].Version != 2 || after[1] != first[0] {
		t.Errorf("the secret before is still accepted beside the new one: %d, %v", len(after), err)
	}
}
