package keyring

import (
	"strings"
	"testing"
)

func baseBind(org, row string) Binding {
	return Binding{Purpose: PurposeSecrets, Org: org, Table: "t", Column: "c", Row: row}
}

// Each Organization has its own key-encryption key and data keys: a value sealed for one never opens for another, even
// if the binding is made to look the same, and the default Organization's stay under the installation's keys.
func TestEachOrganizationHasItsOwnKeys(t *testing.T) {
	db := newDB(t)
	k, err := Open(ctx, db, holder(t), Options{})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := k.Seal(ctx, baseBind("bs_a", "r"), []byte("canary-of-a"))
	b, _ := k.Seal(ctx, baseBind("bs_b", "r"), []byte("canary-of-b"))
	d, _ := k.Seal(ctx, baseBind("", "r"), []byte("canary-of-default"))
	for _, c := range []struct{ org, sealed, want string }{{"bs_a", a, "canary-of-a"}, {"bs_b", b, "canary-of-b"}, {"", d, "canary-of-default"}} {
		if got, err := k.Open(ctx, baseBind(c.org, "r"), c.sealed); err != nil || string(got) != c.want {
			t.Fatalf("%q: %q %v", c.org, got, err)
		}
	}
	for _, c := range []struct{ name, org, sealed string }{{"A's value as B", "bs_b", a}, {"B's value as A", "bs_a", b}, {"A's value as default", "", a}, {"the default's as A", "bs_a", d}} {
		if got, err := k.Open(ctx, baseBind(c.org, "r"), c.sealed); err == nil {
			t.Errorf("%s opened: %q", c.name, got)
		}
	}
	// Different key material, not only different bound data: A's data key opens nothing of B's even with B's binding
	// forced onto it. The stored keys differ, and sit under different key-encryption keys.
	rows, _ := k.keys.DEKs(ctx)
	wrapped := map[string]string{}
	for _, r := range rows {
		rec, _, _ := k.keys.DEK(ctx, r.Org, r.Purpose, r.Version)
		wrapped[r.Org] = rec.Wrapped
	}
	if wrapped["bs_a"] == wrapped["bs_b"] || wrapped["bs_a"] == wrapped[""] {
		t.Error("two Organizations hold the same wrapped data key")
	}
	ra, _ := db.BaseKEKs(ctx, "bs_a")
	rb, _ := db.BaseKEKs(ctx, "bs_b")
	if len(ra) != 1 || len(rb) != 1 || ra[0].Wrapped == rb[0].Wrapped {
		t.Errorf("key-encryption keys: %+v %+v", ra, rb)
	}
	if rd, _ := db.BaseKEKs(ctx, ""); len(rd) != 0 {
		t.Error("the default Organization has a key-encryption key of its own: it must stay under the installation's")
	}
	// A new process (no memory of the keys) opens all of it again from the database and the root key.
	k2, err := Open(ctx, db, k.primary, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k2.Open(ctx, baseBind("bs_a", "r"), a); err != nil || string(got) != "canary-of-a" {
		t.Fatalf("after a restart: %q %v", got, err)
	}
}

// Rotating one Organization's key-encryption key re-wraps only its data keys and loses nothing; the others' keys are
// not touched.
func TestRotatingOneOrganizationsKeyTouchesNoOther(t *testing.T) {
	db := newDB(t)
	k, _ := Open(ctx, db, holder(t), Options{})
	a, _ := k.Seal(ctx, baseBind("bs_a", "r"), []byte("a"))
	b, _ := k.Seal(ctx, baseBind("bs_b", "r"), []byte("b"))
	before, _ := db.BaseKEKs(ctx, "bs_b")

	res, err := k.RotateBaseKEK(ctx, "bs_a")
	if err != nil || res.KEKVersion != 2 || res.Rewrapped == 0 || res.Retired != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	if after, _ := db.BaseKEKs(ctx, "bs_b"); len(after) != len(before) || after[0].Wrapped != before[0].Wrapped || after[0].Retired != 0 {
		t.Errorf("B's key changed when A's was rotated: %+v %+v", before, after)
	}
	rows, _ := db.BaseKEKs(ctx, "bs_a")
	if len(rows) != 2 || rows[0].Retired == 0 || rows[1].Retired != 0 {
		t.Errorf("A's keys after the rotation: %+v", rows)
	}
	// Fresh process: both still open, A under its new key.
	k2, _ := Open(ctx, db, k.primary, Options{})
	if got, err := k2.Open(ctx, baseBind("bs_a", "r"), a); err != nil || string(got) != "a" {
		t.Fatalf("A after its rotation: %q %v", got, err)
	}
	if got, err := k2.Open(ctx, baseBind("bs_b", "r"), b); err != nil || string(got) != "b" {
		t.Fatalf("B after A's rotation: %q %v", got, err)
	}
	// New values keep working, and the installation's own rotation leaves an Organization's keys alone.
	if _, err := k2.RotateKEK(ctx); err != nil {
		t.Fatal(err)
	}
	if got, err := k2.Open(ctx, baseBind("bs_a", "r"), a); err != nil || string(got) != "a" {
		t.Fatalf("A after the installation's rotation: %q %v", got, err)
	}
}

// Shredding an Organization destroys its keys: its sealed values cannot be opened again, by this process or a new one,
// and no other Organization is affected.
func TestShreddingAnOrganizationMakesItsValuesUnreadable(t *testing.T) {
	db := newDB(t)
	k, _ := Open(ctx, db, holder(t), Options{})
	a, _ := k.Seal(ctx, baseBind("bs_a", "r"), []byte("secret-a"))
	b, _ := k.Seal(ctx, baseBind("bs_b", "r"), []byte("secret-b"))
	deks, keks, err := k.ShredBase(ctx, "bs_a")
	if err != nil || deks != 1 || keks != 1 {
		t.Fatalf("%d %d %v", deks, keks, err)
	}
	if _, err := k.Open(ctx, baseBind("bs_a", "r"), a); err == nil {
		t.Fatal("a shredded Organization's value opened in the process that sealed it")
	}
	k2, _ := Open(ctx, db, k.primary, Options{})
	if _, err := k2.Open(ctx, baseBind("bs_a", "r"), a); err == nil {
		t.Fatal("a shredded Organization's value opened in a new process")
	}
	if got, err := k2.Open(ctx, baseBind("bs_b", "r"), b); err != nil || string(got) != "secret-b" {
		t.Fatalf("B after A was shredded: %q %v", got, err)
	}
	if _, _, err := k.ShredBase(ctx, ""); err == nil {
		t.Error("the default Organization's keys were shredded")
	}
	// Sealing for the shredded Organization again makes new keys: the old values stay lost.
	if _, err := k2.Seal(ctx, baseBind("bs_a", "r"), []byte("new")); err != nil {
		t.Fatal(err)
	}
	if _, err := k2.Open(ctx, baseBind("bs_a", "r"), a); err == nil {
		t.Fatal("the old value opened under the new keys")
	}
}

// Replacing the root key re-wraps the Organizations' key-encryption keys too: with only the new root key, everything
// still opens.
func TestReplacingTheRootKeyRewrapsEveryOrganizationsKey(t *testing.T) {
	db := newDB(t)
	oldH, newH := holder(t), holder(t)
	k, _ := Open(ctx, db, oldH, Options{})
	a, _ := k.Seal(ctx, baseBind("bs_a", "r"), []byte("a"))
	d, _ := k.Seal(ctx, baseBind("", "r"), []byte("d"))
	k2, err := Open(ctx, db, newH, Options{Previous: []Holder{oldH}})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k2.Open(ctx, baseBind("bs_a", "r"), a); err != nil || string(got) != "a" {
		t.Fatalf("through the previous holder: %q %v", got, err)
	}
	if !k2.NeedsRewrap() {
		t.Error("the keyring does not say a rewrap is due")
	}
	n, err := k2.Rewrap(ctx)
	if err != nil || n != 2 {
		t.Fatalf("rewrapped %d: %v", n, err)
	}
	k3, err := Open(ctx, db, newH, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got, err := k3.Open(ctx, baseBind("bs_a", "r"), a); err != nil || string(got) != "a" {
		t.Fatalf("with only the new root key: %q %v", got, err)
	}
	if got, err := k3.Open(ctx, baseBind("", "r"), d); err != nil || string(got) != "d" {
		t.Fatalf("the default Organization: %q %v", got, err)
	}
	if _, err := Open(ctx, db, oldH, Options{}); err == nil || !strings.Contains(err.Error(), "key_file") {
		t.Errorf("the old root key still opens the keys: %v", err)
	}
}
