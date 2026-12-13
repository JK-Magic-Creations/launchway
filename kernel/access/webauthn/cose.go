package webauthn

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math/big"
	"slices"
)

// The COSE algorithms this package accepts, and nothing else: ECDSA with P-256 and SHA-256, Ed25519, and RSASSA-PKCS1-v1_5
// with SHA-256 and a modulus of 2048 to 4096 bits. They are what the registration options offer, in this order of preference.
const (
	AlgES256 int64 = -7
	AlgEdDSA int64 = -8
	AlgRS256 int64 = -257
)

// Algorithms are the pinned algorithms, in the order the registration options offer them.
func Algorithms() []int64 { return []int64{AlgEdDSA, AlgES256, AlgRS256} }

// ErrKey means a credential public key is not one of the pinned algorithms in its one COSE form.
var ErrKey = errors.New("webauthn: the credential public key is not accepted")

// ErrSignature means a signature does not verify.
var ErrSignature = errors.New("webauthn: the signature does not verify")

// PublicKey is a credential public key, read from its COSE form.
type PublicKey struct {
	Alg int64
	ec  *ecdsa.PublicKey
	ed  ed25519.PublicKey
	rsa *rsa.PublicKey
}

// The exact COSE keys of each key type, in canonical order: kty (1), alg (3), then the parameters of the type.
func ec2Keys() []int64 { return []int64{1, 3, -1, -2, -3} }
func okpKeys() []int64 { return []int64{1, 3, -1, -2} }
func rsaKeys() []int64 { return []int64{1, 3, -1, -2} }

// ParsePublicKey reads a COSE key that is all of in. A key of another type or algorithm, a parameter more or less than its type
// has, a point not on the curve, an RSA modulus out of bounds or an exponent other than 65537 is refused.
func ParsePublicKey(in []byte) (PublicKey, error) {
	v, err := decodeAll(in)
	if err != nil {
		return PublicKey{}, ErrKey
	}
	return publicKeyOf(v)
}

func publicKeyOf(v value) (PublicKey, error) {
	if v.kind != kindMap {
		return PublicKey{}, ErrKey
	}
	kty, ok1 := intAt(v, 1)
	alg, ok2 := intAt(v, 3)
	if !ok1 || !ok2 {
		return PublicKey{}, ErrKey
	}
	switch {
	case kty == 2 && alg == AlgES256 && hasKeys(v, ec2Keys()):
		return ec2Key(v)
	case kty == 1 && alg == AlgEdDSA && hasKeys(v, okpKeys()):
		return okpKey(v)
	case kty == 3 && alg == AlgRS256 && hasKeys(v, rsaKeys()):
		return rsaKey(v)
	}
	return PublicKey{}, ErrKey
}

func ec2Key(v value) (PublicKey, error) {
	crv, ok := intAt(v, -1)
	x, okx := bytesAt(v, -2)
	y, oky := bytesAt(v, -3)
	if !ok || crv != 1 || !okx || !oky || len(x) != 32 || len(y) != 32 {
		return PublicKey{}, ErrKey
	}
	point := append(append([]byte{4}, x...), y...)
	pub, err := ecdsa.ParseUncompressedPublicKey(elliptic.P256(), point)
	if err != nil {
		return PublicKey{}, ErrKey
	}
	return PublicKey{Alg: AlgES256, ec: pub}, nil
}

func okpKey(v value) (PublicKey, error) {
	crv, ok := intAt(v, -1)
	x, okx := bytesAt(v, -2)
	if !ok || crv != 6 || !okx || len(x) != ed25519.PublicKeySize || !canonicalEd25519(x) || smallOrderEd25519(x) {
		return PublicKey{}, ErrKey
	}
	return PublicKey{Alg: AlgEdDSA, ed: ed25519.PublicKey(slices.Clone(x))}, nil
}

// canonicalEd25519 says whether an Ed25519 public key is the one encoding of its point: its y, the low 255 bits, is below
// p = 2^255 - 19. The standard library's verification accepts the other encodings of the same point.
func canonicalEd25519(k []byte) bool {
	if k[0] < 0xed || k[31]&0x7f != 0x7f {
		return true
	}
	for _, b := range k[1:31] {
		if b != 0xff {
			return true
		}
	}
	return false
}

// smallOrderEd25519 says whether an Ed25519 public key is a point of order 1, 2, 4 or 8, with either sign bit: a key for which a
// signature can verify for any message. The eight points have these canonical encodings (with x = 0 the sign bit is also
// refused).
func smallOrderEd25519(k []byte) bool {
	y := slices.Clone(k)
	y[31] &= 0x7f
	for _, h := range []string{
		"0100000000000000000000000000000000000000000000000000000000000000",
		"ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f",
		"0000000000000000000000000000000000000000000000000000000000000000",
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a",
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05",
	} {
		if b, err := hex.DecodeString(h); err == nil && bytes.Equal(y, b) {
			return true
		}
	}
	return false
}

func rsaKey(v value) (PublicKey, error) {
	n, okn := bytesAt(v, -1)
	e, oke := bytesAt(v, -2)
	// The modulus in its shortest big-endian form, 2048 to 4096 bits; the exponent 65537 in its shortest form.
	if !okn || !oke || len(n) < 256 || len(n) > 512 || n[0] == 0 || len(e) != 3 || e[0] != 1 || e[1] != 0 || e[2] != 1 {
		return PublicKey{}, ErrKey
	}
	mod := new(big.Int).SetBytes(n)
	if mod.BitLen() < 2048 || mod.Bit(0) == 0 {
		return PublicKey{}, ErrKey
	}
	return PublicKey{Alg: AlgRS256, rsa: &rsa.PublicKey{N: mod, E: 65537}}, nil
}

// Verify checks a signature over message with the key: an ASN.1 DER ECDSA signature for ES256, a raw signature for Ed25519, a
// PKCS #1 v1.5 signature for RS256.
func (k PublicKey) Verify(message, sig []byte) error {
	digest := sha256.Sum256(message)
	ok := false
	switch {
	case k.Alg == AlgES256 && k.ec != nil:
		ok = ecdsa.VerifyASN1(k.ec, digest[:], sig)
	case k.Alg == AlgEdDSA && len(k.ed) == ed25519.PublicKeySize:
		ok = len(sig) == ed25519.SignatureSize && ed25519.Verify(k.ed, message, sig)
	case k.Alg == AlgRS256 && k.rsa != nil:
		ok = rsa.VerifyPKCS1v15(k.rsa, crypto.SHA256, digest[:], sig) == nil
	}
	if !ok {
		return ErrSignature
	}
	return nil
}

// hasKeys says whether the map has exactly these integer keys, in this (canonical) order.
func hasKeys(v value, want []int64) bool {
	if len(v.keys) != len(want) {
		return false
	}
	for i, k := range v.keys {
		if n, ok := k.int64Of(); !ok || n != want[i] {
			return false
		}
	}
	return true
}

func intAt(v value, key int) (int64, bool) {
	e, ok := v.get(key)
	if !ok {
		return 0, false
	}
	return e.int64Of()
}

func bytesAt(v value, key int) ([]byte, bool) {
	e, ok := v.get(key)
	if !ok || e.kind != kindBytes {
		return nil, false
	}
	return e.bytes, true
}
