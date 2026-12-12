package crypt

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"fmt"
	"io"
)

// The envelope of a sealed value, version 1:
//
//	byte 0       the format version (1)
//	byte 1       the algorithm (1: a key derived with HKDF-SHA256, then AES-256-GCM)
//	bytes 2-5    the version of the Organization's data key, big endian
//	bytes 6-29   the salt: 24 random bytes, new for every value
//	bytes 30-45  the key commitment: 16 bytes derived with the message key
//	bytes 46-    the AES-256-GCM ciphertext and its 16-byte tag
//
// Each value gets a key and a nonce of its own, derived together from the data key and the salt, so a key is only ever used with
// one nonce, for one message: there is no limit on how many values one data key may seal (docs/crypt.md says why).
const (
	// FormatVersion is the version byte of the envelope this build writes, and the only one it reads.
	FormatVersion = 1
	// AlgorithmHKDFAES256GCM names the construction above in the second byte.
	AlgorithmHKDFAES256GCM = 1

	headerLen   = 6
	saltLen     = 24
	commitLen   = 16
	nonceLen    = 12
	tagLen      = 16
	minEnvelope = headerLen + saltLen + commitLen + tagLen
	keyLen      = 32

	// MaxPlaintext is the longest value Seal takes. A column holds small values; bytes of customer content that are larger
	// go to a blob store.
	MaxPlaintext = 4 << 20

	// MinSealedBytes is the shortest envelope there is (an empty value): a CHECK on a sealed column states it.
	MinSealedBytes = minEnvelope
)

// Sealed is a value sealed for one column of one row of one Organization. It is the only type a sealed column has in Go: the
// generated queries (sqlc.yaml overrides every column named *_sealed to it) read and write nothing else, and it can be made
// only by Service.Seal or by ParseSealed, which refuses bytes that are not an envelope. The zero value is the database's NULL.
type Sealed struct{ b []byte }

// ParseSealed reads the bytes of an envelope. It checks the shape only (the format, the algorithm, the length): opening
// is what proves the value is whole and belongs where it is.
func ParseSealed(b []byte) (Sealed, error) {
	if err := checkShape(b); err != nil {
		return Sealed{}, err
	}
	return Sealed{b: append([]byte(nil), b...)}, nil
}

func checkShape(b []byte) error {
	switch {
	case len(b) < minEnvelope, len(b) > minEnvelope+MaxPlaintext:
		return ErrMalformed
	case b[0] != FormatVersion, b[1] != AlgorithmHKDFAES256GCM:
		return ErrMalformed
	}
	return nil
}

// BytesValue is how the database driver reads the value to write it; the zero value is NULL.
func (s Sealed) BytesValue() ([]byte, error) { return s.b, nil }

// ScanBytes is how the database driver hands the value read. NULL gives the zero value; bytes that are not an envelope are an
// error, so a value written around the type cannot be read as if it were sound.
func (s *Sealed) ScanBytes(v []byte) error {
	if v == nil {
		*s = Sealed{}
		return nil
	}
	parsed, err := ParseSealed(v)
	if err != nil {
		return err
	}
	*s = parsed
	return nil
}

// IsZero says the value is NULL.
func (s Sealed) IsZero() bool { return s.b == nil }

// Len is the number of bytes of the envelope.
func (s Sealed) Len() int { return len(s.b) }

// Bytes is a copy of the envelope, for transport or a test.
func (s Sealed) Bytes() []byte { return append([]byte(nil), s.b...) }

// KeyVersion is the version of the data key the value was sealed with (0 for the zero value).
func (s Sealed) KeyVersion() uint32 {
	if len(s.b) < headerLen {
		return 0
	}
	return binary.BigEndian.Uint32(s.b[2:6])
}

// String never shows the bytes.
func (s Sealed) String() string { return fmt.Sprintf("sealed(%d bytes)", len(s.b)) }

// GoString never shows the bytes either, so %#v of a struct that holds one does not print it.
func (s Sealed) GoString() string { return s.String() }

// messageKey derives the key of one value and its commitment from the data key, the salt and the header.
func messageKey(dataKey *[keyLen]byte, header, salt []byte) (key [keyLen]byte, commit [commitLen]byte, nonce [nonceLen]byte, err error) {
	info := append([]byte("launchway/crypt/v1/message-key\x00"), header...)
	okm, err := hkdf.Key(sha256.New, dataKey[:], salt, string(info), keyLen+commitLen+nonceLen)
	if err != nil {
		return key, commit, nonce, ErrInvalid
	}
	copy(key[:], okm[:keyLen])
	copy(commit[:], okm[keyLen:keyLen+commitLen])
	copy(nonce[:], okm[keyLen+commitLen:])
	clear(okm)
	return key, commit, nonce, nil
}

// sealBytes makes the envelope of plaintext under dataKey. The salt is a parameter so that a test can fix it; Seal gives it
// random bytes.
func sealBytes(dataKey *[keyLen]byte, keyVersion uint32, salt, plaintext, bound []byte) ([]byte, error) {
	if len(plaintext) > MaxPlaintext {
		return nil, ErrTooLarge
	}
	if len(salt) != saltLen {
		return nil, ErrInvalid
	}
	out := make([]byte, headerLen, minEnvelope+len(plaintext))
	out[0], out[1] = FormatVersion, AlgorithmHKDFAES256GCM
	binary.BigEndian.PutUint32(out[2:6], keyVersion)
	key, commit, nonce, err := messageKey(dataKey, out[:headerLen], salt)
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	aead, err := newGCM(&key)
	if err != nil {
		return nil, err
	}
	out = append(out, salt...)
	out = append(out, commit[:]...)
	// The nonce comes from the same derivation as the key, which is new for every value, so no key is used with two nonces.
	out = aead.Seal(out, nonce[:], plaintext, associated(out[:headerLen], bound))
	return out, nil
}

// openBytes opens an envelope that sealBytes made. Whatever is wrong (the key, the binding, a changed byte) gives
// ErrCannotOpen.
func openBytes(dataKey *[keyLen]byte, envelope, bound []byte) ([]byte, error) {
	if err := checkShape(envelope); err != nil {
		return nil, err
	}
	header, salt := envelope[:headerLen], envelope[headerLen:headerLen+saltLen]
	commitGiven := envelope[headerLen+saltLen : headerLen+saltLen+commitLen]
	key, commit, nonce, err := messageKey(dataKey, header, salt)
	if err != nil {
		return nil, err
	}
	defer clear(key[:])
	if subtle.ConstantTimeCompare(commit[:], commitGiven) != 1 {
		return nil, ErrCannotOpen
	}
	aead, err := newGCM(&key)
	if err != nil {
		return nil, err
	}
	plain, err := aead.Open(nil, nonce[:], envelope[headerLen+saltLen+commitLen:], associated(header, bound))
	if err != nil {
		return nil, ErrCannotOpen
	}
	return plain, nil
}

func newGCM(key *[keyLen]byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, ErrInvalid
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, ErrInvalid
	}
	return aead, nil
}

// associated is what the tag also covers: the header (so the key version cannot be changed) and the binding.
func associated(header, bound []byte) []byte {
	out := make([]byte, 0, len(header)+len(bound))
	return append(append(out, header...), bound...)
}

// randomSalt reads the salt of one value from the system's source of randomness.
func randomSalt() ([]byte, error) {
	salt := make([]byte, saltLen)
	if _, err := io.ReadFull(rand.Reader, salt); err != nil {
		return nil, ErrKeyUnavailable
	}
	return salt, nil
}

// newDataKey makes a key of 32 random bytes.
func newDataKey() (k [keyLen]byte, err error) {
	if _, err = io.ReadFull(rand.Reader, k[:]); err != nil {
		return k, ErrKeyUnavailable
	}
	return k, nil
}
