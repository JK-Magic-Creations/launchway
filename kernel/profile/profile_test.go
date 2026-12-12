package profile_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/profile"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const marker = "Zephyr-Holdings-Display-Name"

type world struct {
	t    *testing.T
	cell *wall.Cell
	keys *crypt.Service
	p    *profile.Profiles
	a, b tenancy.Scope
}

func newWorld(t *testing.T) *world {
	t.Helper()
	keys := crypttest.New(t)
	cell, url := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	testlib.Guard(t, url, marker)
	p, err := profile.New(keys)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, cell: cell, keys: keys, p: p, a: wall.NewOrganization(t, cell, "org-a"), b: wall.NewOrganization(t, cell, "org-b")}
	crypttest.Provision(t, keys, w.a)
	crypttest.Provision(t, keys, w.b)
	return w
}

func (w *world) in(scope tenancy.Scope, fn func(context.Context, tenancy.Tx) error) error {
	return tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, fn)
}

func (w *world) set(scope tenancy.Scope, name string) error {
	return w.in(scope, func(ctx context.Context, tx tenancy.Tx) error { return w.p.SetName(ctx, tx, scope, name) })
}

func (w *world) name(scope tenancy.Scope) (name string, err error) {
	err = w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		name, err = w.p.Name(ctx, tx, scope)
		return err
	})
	return name, err
}

func TestAnOrganizationsNameIsKeptSealedAndReadBack(t *testing.T) {
	w := newWorld(t)
	if _, err := w.name(w.a); !errors.Is(err, profile.ErrNoName) {
		t.Fatalf("before any name: %v", err)
	}
	if err := w.set(w.a, marker); err != nil {
		t.Fatal(err)
	}
	if err := w.set(w.b, "Other"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.name(w.a); err != nil || got != marker {
		t.Fatalf("got %q, %v", got, err)
	}
	if err := w.set(w.a, "Renamed"); err != nil {
		t.Fatal(err)
	}
	if got, err := w.name(w.a); err != nil || got != "Renamed" {
		t.Fatalf("after a rename: %q, %v", got, err)
	}
	if got, err := w.name(w.b); err != nil || got != "Other" {
		t.Fatalf("the other Organization: %q, %v", got, err)
	}
}

func TestANameThatIsRefusedIsNeverSealed(t *testing.T) {
	w := newWorld(t)
	for _, bad := range []string{"", " padded", "padded ", strings.Repeat("n", 101)} {
		if err := w.set(w.a, bad); !errors.Is(err, profile.ErrInvalidName) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if profile.ValidateName("fine") != nil {
		t.Error("a good name was refused")
	}
}

func TestANameIsCountedInCharactersAndRefusesAnySpaceAtEitherEndAndBrokenText(t *testing.T) {
	if err := profile.ValidateName(strings.Repeat("名", 100)); err != nil {
		t.Errorf("a name of 100 characters (300 bytes) was refused: %v", err)
	}
	for _, bad := range []string{strings.Repeat("名", 101), "\tname", "name\n", "\u00a0name", "name\u3000", "na\xffme"} {
		if err := profile.ValidateName(bad); !errors.Is(err, profile.ErrInvalidName) {
			t.Errorf("%q was accepted: %v", bad, err)
		}
	}
}

func TestTheNameOfADeletedOrganizationIsGoneWithItsKey(t *testing.T) {
	w := newWorld(t)
	if err := w.set(w.a, marker); err != nil {
		t.Fatal(err)
	}
	id := w.a.Organization().ID()
	if _, err := w.cell.BeginDeletion(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	for {
		done, err := wall.SweepBatches(t.Context(), w.cell, id, 5)
		if err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
	}
	if _, err := w.name(w.a); err == nil {
		t.Error("the name of a deleted Organization was read")
	}
}

func TestAProfileIsNotReadableFromAnotherOrganization(t *testing.T) {
	w := newWorld(t)
	if err := w.set(w.a, marker); err != nil {
		t.Fatal(err)
	}
	if got, err := w.name(w.b); err == nil {
		t.Errorf("the other Organization read %q", got)
	}
}

func TestProfilesNeedAKeyService(t *testing.T) {
	if _, err := profile.New(nil); !errors.Is(err, profile.ErrNoCrypt) {
		t.Errorf("no keys: %v", err)
	}
}
