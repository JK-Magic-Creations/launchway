package webauthn

import (
	"bytes"
	"encoding/hex"
	"errors"
	"testing"
)

// Each way bytes can be CBOR and not the one canonical form is refused: a longer argument than the value needs, an indefinite
// length, a tag, a floating-point number or a simple value other than false, true and null, map keys out of order or repeated, a
// key that is not an integer or a text, text that is not UTF-8, a length past the end, bytes after the item, and nesting or a
// number of items past the bounds.
func TestOnlyCanonicalCBORIsRead(t *testing.T) {
	for name, in := range map[string]string{
		"a small integer in a byte":           "1817",
		"a byte-sized integer in two bytes":   "190017",
		"a two-byte integer in four":          "1a00000100",
		"a four-byte integer in eight":        "1b0000000000010000",
		"an indefinite byte string":           "5f4101ff",
		"an indefinite array":                 "9f01ff",
		"an indefinite map":                   "bf0101ff",
		"a tag":                               "c11a514b67b0",
		"a half float":                        "f93c00",
		"a double":                            "fb3ff0000000000000",
		"undefined":                           "f7",
		"a simple value":                      "f0",
		"map keys out of order":               "a2020101",
		"a repeated map key":                  "a201010102",
		"a negative key before a positive":    "a2200101",
		"a longer key before a shorter":       "a2626161016161",
		"a key that is a byte string":         "a14101f6",
		"a key that is an array":              "a18001",
		"text that is not UTF-8":              "62c328",
		"a length past the end":               "4501",
		"bytes after the item":                "0101",
		"an array that is cut":                "8301",
		"nesting past the bound":              "8181818181818101",
		"nothing":                             "",
		"a reserved argument":                 "1c",
		"a map of more items than the bound":  "b8ff",
		"an array of more items than allowed": "98ff",
	} {
		b, err := hex.DecodeString(in)
		if err != nil {
			t.Fatal(name, err)
		}
		if _, err = decodeAll(b); !errors.Is(err, ErrCBOR) {
			t.Errorf("%s (%s): %v", name, in, err)
		}
	}
}

// The canonical forms are read, with the values they encode.
func TestCanonicalCBORIsReadWithItsValues(t *testing.T) {
	for in, check := range map[string]func(value) bool{
		"17":                 func(v value) bool { n, ok := v.int64Of(); return ok && n == 23 },
		"1818":               func(v value) bool { n, ok := v.int64Of(); return ok && n == 24 },
		"190100":             func(v value) bool { n, ok := v.int64Of(); return ok && n == 256 },
		"1a00010000":         func(v value) bool { n, ok := v.int64Of(); return ok && n == 65536 },
		"1b0000000100000000": func(v value) bool { n, ok := v.int64Of(); return ok && n == 1<<32 },
		"390101":             func(v value) bool { n, ok := v.int64Of(); return ok && n == -258 },
		"1bffffffffffffffff": func(v value) bool { _, ok := v.int64Of(); return !ok },
		"4401020304":         func(v value) bool { return bytes.Equal(v.bytes, []byte{1, 2, 3, 4}) },
		"63666d74":           func(v value) bool { return v.text == "fmt" },
		"a0":                 func(v value) bool { return v.kind == kindMap && len(v.keys) == 0 },
		"f5":                 func(v value) bool { return v.simple == 21 },
		"a30102032661610a":   func(v value) bool { e, ok := v.get("a"); n, _ := e.int64Of(); return ok && n == 10 },
		"8301820203a0":       func(v value) bool { return len(v.items) == 3 && len(v.items[1].items) == 2 },
	} {
		b, err := hex.DecodeString(in)
		if err != nil {
			t.Fatal(err)
		}
		v, err := decodeAll(b)
		if err != nil || !check(v) || !bytes.Equal(v.raw, b) {
			t.Errorf("%s: %+v %v", in, v, err)
		}
	}
}

// checkCBOR is what the fuzz target holds for any input: no panic, a refusal is ErrCBOR, and an item that is read is all of the
// input, read back byte for byte, with every map's keys in canonical order.
func checkCBOR(t *testing.T, in []byte) {
	t.Helper()
	v, err := decodeAll(in)
	if err != nil {
		if !errors.Is(err, ErrCBOR) {
			t.Fatalf("an unexpected error: %v", err)
		}
		return
	}
	if !bytes.Equal(v.raw, in) {
		t.Fatal("the item read is not the input")
	}
	var walk func(value)
	walk = func(v value) {
		for i := 1; i < len(v.keys); i++ {
			if !canonicalLess(v.keys[i-1].raw, v.keys[i].raw) {
				t.Fatal("a map was read with its keys out of order")
			}
		}
		for _, e := range append(append([]value(nil), v.items...), v.vals...) {
			walk(e)
		}
	}
	walk(v)
}

// checkAuthData is what the fuzz target holds for any authenticator data: no panic, a refusal is one of the refusals of this
// package, and data that is read has a credential when and only when the AT flag says so, of a pinned algorithm and an id of at
// most 1023 bytes, and a backup state only with backup eligibility.
func checkAuthData(t *testing.T, in []byte) {
	t.Helper()
	a, err := ParseAuthData(in)
	if err != nil {
		if !errors.Is(err, ErrAuthData) && !errors.Is(err, ErrKey) {
			t.Fatalf("an unexpected error: %v", err)
		}
		return
	}
	attested := a.Flags&flagAT != 0
	if attested != (len(a.CredentialID) > 0) || len(a.CredentialID) > maxCredentialID || a.BackedUp() && !a.BackupEligible() {
		t.Fatal("authenticator data was read that breaks its own rules")
	}
	if attested {
		if _, kerr := ParsePublicKey(a.PublicKeyCOSE); kerr != nil {
			t.Fatalf("the credential's key does not read back: %v", kerr)
		}
	}
}

func seeds(t testing.TB) [][]byte {
	var out [][]byte
	for _, v := range vectors(t) {
		att := unhex(t, v.Registration.AttestationObject)
		out = append(out, att, unhex(t, v.Authentication.AuthenticatorData))
		if a, err := decodeAll(att); err == nil {
			if raw, ok := a.get("authData"); ok {
				out = append(out, raw.bytes)
			}
		}
	}
	return out
}

// FuzzCBOR feeds arbitrary bytes to the CBOR reader.
func FuzzCBOR(f *testing.F) {
	for _, s := range seeds(f) {
		f.Add(s)
	}
	f.Fuzz(checkCBOR)
}

// FuzzAuthData feeds arbitrary bytes to the reader of authenticator data.
func FuzzAuthData(f *testing.F) {
	for _, s := range seeds(f) {
		f.Add(s)
	}
	f.Fuzz(checkAuthData)
}

// The test gate runs the checks of both fuzz targets on 20000 mutations of each seed, from a fixed seed, so a run is the same
// everywhere and writes nothing to the fuzz cache. `make fuzz-webauthn` is the open-ended run.
func TestTheReadersHoldOnMutatedInputs(t *testing.T) {
	state := 4242
	next := func(n int) int {
		state = (state*1103515245 + 12345) & 0x7fffffff
		return (state >> 8) % n
	}
	flips := []byte{0x01, 0x02, 0x04, 0x08, 0x10, 0x20, 0x40, 0x80, 0x1f, 0xe0, 0xff, 0x18, 0x19}
	for _, good := range seeds(t) {
		for range 20000 / len(seeds(t)) * 4 {
			in := bytes.Clone(good)
			for range 1 + next(3) {
				in[next(len(in))] ^= flips[next(len(flips))]
			}
			if next(4) == 0 {
				in = in[:next(len(in)+1)]
			}
			checkCBOR(t, in)
			checkAuthData(t, in)
		}
	}
}
