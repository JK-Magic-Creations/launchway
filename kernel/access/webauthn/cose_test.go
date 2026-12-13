package webauthn

import (
	"crypto/ed25519"
	"encoding/hex"
	"errors"
	"testing"
)

// okp is the canonical COSE form of an Ed25519 public key: kty 1 (OKP), alg -8 (EdDSA), crv 6 (Ed25519), x.
func okp(x []byte) []byte {
	return append([]byte{0xa4, 0x01, 0x01, 0x03, 0x27, 0x20, 0x06, 0x21, 0x58, 0x20}, x...)
}

// An Ed25519 key is accepted only in the one encoding of its point and only when the point is not of small order: a key of
// small order lets a signature verify for any message, and a second encoding is a second credential for one key.
func TestAnEd25519KeyIsCanonicalAndNotOfSmallOrder(t *testing.T) {
	pub, ok := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize)).Public().(ed25519.PublicKey)
	if !ok {
		t.Fatal("not an Ed25519 key")
	}
	if _, err := ParsePublicKey(okp(pub)); err != nil {
		t.Fatalf("a key of the generator's group: %v", err)
	}
	for name, h := range map[string]string{
		"the identity":                   "0100000000000000000000000000000000000000000000000000000000000000",
		"the identity with its sign set": "0100000000000000000000000000000000000000000000000000000000000080",
		"the point of order 2":           "ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"a point of order 4":             "0000000000000000000000000000000000000000000000000000000000000000",
		"the other point of order 4":     "0000000000000000000000000000000000000000000000000000000000000080",
		"a point of order 8":             "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
		"another point of order 8":       "c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac03fa",
		"a third point of order 8":       "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
		"a fourth point of order 8":      "26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc85",
		"y equal to p":                   "edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"y above p, the identity again":  "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"y above p with its sign set":    "eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff",
		"the largest y":                  "ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
	} {
		x, err := hex.DecodeString(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = ParsePublicKey(okp(x)); !errors.Is(err, ErrKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
