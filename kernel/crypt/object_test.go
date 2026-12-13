package crypt_test

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// objectKey derives the key of an object of the Organization from its active data key.
func (w *world) objectKey(scope tenancy.Scope, binding []byte) (crypt.ObjectKey, error) {
	w.t.Helper()
	var k crypt.ObjectKey
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		k, err = w.svc.ObjectKey(ctx, tx, scope, binding)
		return err
	})
	return k, err
}

// objectKeyOf derives the key of an object from the data key of a version.
func (w *world) objectKeyOf(scope tenancy.Scope, version uint32, binding []byte) (crypt.ObjectKey, error) {
	w.t.Helper()
	var k crypt.ObjectKey
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		k, err = w.svc.ObjectKeyOfVersion(ctx, tx, scope, version, binding)
		return err
	})
	return k, err
}

// sealed seals a text with the key of an object under a fixed nonce, so two keys can be compared by what they make.
func sealed(k crypt.ObjectKey, text string) []byte {
	return k.AEAD().Seal(nil, make([]byte, crypt.ObjectNonceLen), []byte(text), nil)
}

// The key of an object is a function of the Organization's data key and the object's binding: the same binding gives the same
// key and commitment again, any other binding or Organization an unrelated one, and the version it came from is named.
func TestTheKeyOfAnObjectIsItsOwnAndCommittedTo(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	w.provision(w.b)
	k, err := w.objectKey(w.a, []byte("object-1"))
	if err != nil {
		t.Fatal(err)
	}
	if k.IsZero() || k.KeyVersion() != 1 || k.AEAD().NonceSize() != crypt.ObjectNonceLen || k.AEAD().Overhead() != crypt.ObjectTagLen {
		t.Fatalf("the key of an object: zero %v, version %d", k.IsZero(), k.KeyVersion())
	}
	again, err := w.objectKeyOf(w.a, 1, []byte("object-1"))
	if err != nil || again.Commitment() != k.Commitment() || !bytes.Equal(sealed(again, "x"), sealed(k, "x")) {
		t.Fatalf("the same binding gave another key: %v", err)
	}
	others := map[string]func() (crypt.ObjectKey, error){
		"another object":       func() (crypt.ObjectKey, error) { return w.objectKey(w.a, []byte("object-2")) },
		"another Organization": func() (crypt.ObjectKey, error) { return w.objectKey(w.b, []byte("object-1")) },
	}
	for name, derive := range others {
		o, derr := derive()
		if derr != nil {
			t.Fatal(derr)
		}
		if o.Commitment() == k.Commitment() || bytes.Equal(sealed(o, "x"), sealed(k, "x")) {
			t.Errorf("%s has the key of the first", name)
		}
	}
	if k.Commitment() == [crypt.ObjectCommitLen]byte{} {
		t.Error("the commitment is zero")
	}
}

// After a rotation a new object takes the new version, and an object made before is opened with the version it names.
func TestAnObjectIsOpenedWithTheVersionItNamesAfterARotation(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	old, err := w.objectKey(w.a, []byte("before"))
	if err != nil {
		t.Fatal(err)
	}
	if err = w.svc.Rotate(t.Context(), w.a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	fresh, err := w.objectKey(w.a, []byte("after"))
	if err != nil || fresh.KeyVersion() != 2 {
		t.Fatalf("a new object after a rotation: version %d, %v", fresh.KeyVersion(), err)
	}
	reopened, err := w.objectKeyOf(w.a, old.KeyVersion(), []byte("before"))
	if err != nil || reopened.Commitment() != old.Commitment() {
		t.Fatalf("the old object with its version: %v", err)
	}
	if other, oerr := w.objectKeyOf(w.a, 2, []byte("before")); oerr != nil || other.Commitment() == old.Commitment() {
		t.Errorf("the old object under the new version: %v", oerr)
	}
}

// Once the Organization's keys are destroyed no object key can be derived from them, old or new.
func TestNoObjectKeyComesFromDestroyedKeys(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	if err := w.svc.Shred(t.Context(), w.a); err != nil {
		t.Fatal(err)
	}
	if _, err := w.objectKey(w.a, []byte("o")); !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("a new object key: %v", err)
	}
	if _, err := w.objectKeyOf(w.a, 1, []byte("o")); !errors.Is(err, crypt.ErrDestroyed) {
		t.Errorf("an old object key: %v", err)
	}
}

// A binding is 1 to 1024 bytes, a version is at least 1, and a root key is RootKeyLen bytes that are not all zero.
func TestWhatAnObjectKeyIsMadeFromIsChecked(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	for name, b := range map[string][]byte{"empty": nil, "too long": make([]byte, 1025)} {
		if _, err := w.objectKey(w.a, b); !errors.Is(err, crypt.ErrInvalid) {
			t.Errorf("a binding that is %s: %v", name, err)
		}
		if _, err := crypt.DeriveObjectKey(bytes.Repeat([]byte{3}, crypt.RootKeyLen), b); !errors.Is(err, crypt.ErrInvalid) {
			t.Errorf("a root-key binding that is %s: %v", name, err)
		}
	}
	if _, err := w.objectKey(w.a, make([]byte, 1024)); err != nil {
		t.Errorf("the longest binding: %v", err)
	}
	if _, err := w.objectKeyOf(w.a, 0, []byte("o")); !errors.Is(err, crypt.ErrInvalid) {
		t.Errorf("version 0: %v", err)
	}
	for name, root := range map[string][]byte{"short": make([]byte, crypt.RootKeyLen-1), "long": bytes.Repeat([]byte{1}, crypt.RootKeyLen+1), "zero": make([]byte, crypt.RootKeyLen)} {
		if _, err := crypt.DeriveObjectKey(root, []byte("o")); !errors.Is(err, crypt.ErrInvalid) {
			t.Errorf("a root key that is %s: %v", name, err)
		}
	}
}

// A root key the customer holds gives keys the same way, version 0, and a different root or binding gives an unrelated key.
func TestARootKeyGivesTheKeysOfItsObjects(t *testing.T) {
	root := bytes.Repeat([]byte{7}, crypt.RootKeyLen)
	k, err := crypt.DeriveObjectKey(root, []byte("o"))
	if err != nil || k.KeyVersion() != 0 {
		t.Fatalf("version %d, %v", k.KeyVersion(), err)
	}
	again, err := crypt.DeriveObjectKey(root, []byte("o"))
	if err != nil || again.Commitment() != k.Commitment() {
		t.Fatalf("the derivation is not a function of its inputs: %v", err)
	}
	other, err := crypt.DeriveObjectKey(bytes.Repeat([]byte{8}, crypt.RootKeyLen), []byte("o"))
	if err != nil || other.Commitment() == k.Commitment() || bytes.Equal(sealed(other, "x"), sealed(k, "x")) {
		t.Errorf("another root gives the same key: %v", err)
	}
	if !(crypt.ObjectKey{}).IsZero() || k.IsZero() {
		t.Error("IsZero")
	}
}

// family derives the key family of an object of the Organization, from its active data key or from a version.
func (w *world) family(scope tenancy.Scope, version uint32, binding []byte) (crypt.ObjectKeyFamily, error) {
	w.t.Helper()
	var f crypt.ObjectKeyFamily
	err := w.in(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		if version == 0 {
			f, err = w.svc.ObjectKeyFamily(ctx, tx, scope, binding)
		} else {
			f, err = w.svc.ObjectKeyFamilyOfVersion(ctx, tx, scope, version, binding)
		}
		return err
	})
	return f, err
}

// The members of a family each have a key of their own, the same again for the same member of the same family, and none of them is
// the key of an object with the family's binding or of a member of another family.
func TestEachMemberOfAKeyFamilyHasAKeyOfItsOwn(t *testing.T) {
	w := newWorld(t, nil)
	w.provision(w.a)
	w.provision(w.b)
	f, err := w.family(w.a, 0, []byte("object-1"))
	if err != nil || f.IsZero() || f.KeyVersion() != 1 {
		t.Fatalf("the family of an object: %v, zero %v, version %d", err, f.IsZero(), f.KeyVersion())
	}
	one, err := f.Key([]byte("member-1"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := w.family(w.a, 1, []byte("object-1"))
	if err != nil {
		t.Fatal(err)
	}
	same, err := again.Key([]byte("member-1"))
	if err != nil || same.Commitment() != one.Commitment() || !bytes.Equal(sealed(same, "x"), sealed(one, "x")) || one.KeyVersion() != 1 {
		t.Fatalf("the same member of the same family gave another key: %v", err)
	}
	unrelated(t, w, f, one)
	if _, err = (crypt.ObjectKeyFamily{}).Key([]byte("member-1")); !errors.Is(err, crypt.ErrInvalid) {
		t.Errorf("a key of a family never made: %v", err)
	}
}

// unrelated checks no other member, object or Organization has the key of the member one of the family f of object-1 of a.
func unrelated(t *testing.T, w *world, f crypt.ObjectKeyFamily, one crypt.ObjectKey) {
	t.Helper()
	object, err := w.objectKey(w.a, []byte("object-1"))
	if err != nil {
		t.Fatal(err)
	}
	otherFamily, err := w.family(w.b, 0, []byte("object-1"))
	if err != nil {
		t.Fatal(err)
	}
	others := map[string]func() (crypt.ObjectKey, error){
		"another member":                     func() (crypt.ObjectKey, error) { return f.Key([]byte("member-2")) },
		"the object's own key":               func() (crypt.ObjectKey, error) { return object, nil },
		"the member of another Organization": func() (crypt.ObjectKey, error) { return otherFamily.Key([]byte("member-1")) },
	}
	for name, derive := range others {
		o, derr := derive()
		if derr != nil {
			t.Fatal(derr)
		}
		if o.Commitment() == one.Commitment() || bytes.Equal(sealed(o, "x"), sealed(one, "x")) {
			t.Errorf("%s has the key of the member", name)
		}
	}
}
