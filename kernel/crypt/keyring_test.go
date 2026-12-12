package crypt

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func ringOf(t *testing.T) *Keyring {
	t.Helper()
	ring, err := NewKeyring(map[KeyRef][]byte{"k1": fixedKeyBytes(1), "k2": fixedKeyBytes(9)})
	if err != nil {
		t.Fatal(err)
	}
	return ring
}

func fixedKeyBytes(seed byte) []byte {
	k := make([]byte, keyLen)
	for i := range k {
		k[i] = seed + byte(i)
	}
	return k
}

func TestAKeyringWrapsAndUnwrapsOnlyForTheSameContext(t *testing.T) {
	ring, ctx := ringOf(t), t.Context()
	wrapped, err := ring.Wrap(ctx, "k1", []byte("0123456789abcdef0123456789abcdef"), []byte("org-1"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := ring.Unwrap(ctx, "k1", wrapped, []byte("org-1"))
	if err != nil || string(got) != "0123456789abcdef0123456789abcdef" {
		t.Fatalf("unwrap: %q, %v", got, err)
	}
	if _, err = ring.Unwrap(ctx, "k1", wrapped, []byte("org-2")); !errors.Is(err, ErrCannotOpen) {
		t.Errorf("another context: %v", err)
	}
	if _, err = ring.Unwrap(ctx, "k2", wrapped, []byte("org-1")); !errors.Is(err, ErrCannotOpen) {
		t.Errorf("another key: %v", err)
	}
	if _, err = ring.Unwrap(ctx, "nowhere", wrapped, nil); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("an unknown reference: %v", err)
	}
	if _, err = ring.Wrap(ctx, "nowhere", nil, nil); !errors.Is(err, ErrUnknownRef) {
		t.Errorf("wrapping under an unknown reference: %v", err)
	}
}

func TestARevokedKeyIsGoneForWrapAndUnwrap(t *testing.T) {
	ring, ctx := ringOf(t), t.Context()
	wrapped, err := ring.Wrap(ctx, "k1", fixedKeyBytes(3), nil)
	if err != nil {
		t.Fatal(err)
	}
	ring.Revoke("k1")
	if _, err = ring.Unwrap(ctx, "k1", wrapped, nil); !errors.Is(err, ErrKeyRevoked) {
		t.Errorf("unwrap: %v", err)
	}
	if _, err = ring.Wrap(ctx, "k1", fixedKeyBytes(3), nil); !errors.Is(err, ErrKeyRevoked) {
		t.Errorf("wrap: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = ring.Wrap(cancelled, "k2", fixedKeyBytes(3), nil); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("a cancelled context: %v", err)
	}
	if _, err = ring.Unwrap(cancelled, "k2", wrapped, nil); !errors.Is(err, ErrKeyUnavailable) {
		t.Errorf("a cancelled context: %v", err)
	}
}

func TestAKeyringIsRefusedWhatItCannotHold(t *testing.T) {
	for name, keys := range map[string]map[KeyRef][]byte{"short": {"k": []byte("short")}, "no name": {"": fixedKeyBytes(1)}, "all zero": {"k": make([]byte, 32)}} {
		if _, err := NewKeyring(keys); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestAKeyringFileIsReadOnlyWhenOnlyItsOwnerCanReadIt(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	good := write("good.json", `{"keys": {"dev": "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"}}`, 0o600)
	ring, err := LoadKeyring(good)
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := ring.Wrap(t.Context(), "dev", fixedKeyBytes(5), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, uerr := ring.Unwrap(t.Context(), "dev", wrapped, nil); uerr != nil || len(got) != keyLen {
		t.Fatalf("a loaded key did not work: %v", uerr)
	}
	for name, p := range map[string]string{
		"readable by others": write("open.json", `{"keys": {}}`, 0o644),
		"not JSON":           write("bad.json", `nope`, 0o600),
		"not hex":            write("hex.json", `{"keys": {"k": "zz"}}`, 0o600),
		"a short key":        write("short.json", `{"keys": {"k": "0001"}}`, 0o600),
		"missing":            filepath.Join(dir, "missing.json"),
	} {
		if _, lerr := LoadKeyring(p); !errors.Is(lerr, ErrInvalid) {
			t.Errorf("%s: %v", name, lerr)
		}
	}
}
