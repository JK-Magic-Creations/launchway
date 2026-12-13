package webauthn

import (
	"encoding/binary"
	"errors"
	"slices"
)

// ErrAuthData means authenticator data does not have the structure of §6.1 of the WebAuthn specification: too short, attested
// credential data that is cut or followed by bytes that are not the extensions it announces, or a backup state without backup
// eligibility.
var ErrAuthData = errors.New("webauthn: the authenticator data is malformed")

// The flags of authenticator data.
const (
	flagUP = 0x01
	flagUV = 0x04
	flagBE = 0x08
	flagBS = 0x10
	flagAT = 0x40
	flagED = 0x80
)

// maxCredentialID is the longest credential id accepted (§7.1 step 26 of the specification).
const maxCredentialID = 1023

// AuthData is authenticator data, read.
type AuthData struct {
	RPIDHash  [32]byte
	Flags     byte
	SignCount uint32
	// AAGUID, CredentialID and PublicKey are the attested credential data; set only when the AT flag is.
	AAGUID       [16]byte
	CredentialID []byte
	PublicKey    PublicKey
	// PublicKeyCOSE is the credential public key as the authenticator encoded it, what is stored.
	PublicKeyCOSE []byte
}

// UserPresent reads the UP flag: the user was present.
func (a AuthData) UserPresent() bool { return a.Flags&flagUP != 0 }

// UserVerified reads the UV flag: the authenticator verified the user (a PIN, a fingerprint).
func (a AuthData) UserVerified() bool { return a.Flags&flagUV != 0 }

// BackupEligible reads the BE flag: the credential may be synced to other devices.
func (a AuthData) BackupEligible() bool { return a.Flags&flagBE != 0 }

// BackedUp reads the BS flag: the credential says it is synced.
func (a AuthData) BackedUp() bool { return a.Flags&flagBS != 0 }

// ParseAuthData reads authenticator data that is all of in: the hash of the RP ID, the flags and the signature counter; the
// attested credential data when the AT flag says there is some (an AAGUID, a credential id of at most 1023 bytes, a COSE key
// of a pinned algorithm in canonical CBOR); the extensions, a canonical CBOR map, when the ED flag says there are some; and
// nothing after them.
func ParseAuthData(in []byte) (AuthData, error) {
	if len(in) < 37 {
		return AuthData{}, ErrAuthData
	}
	var a AuthData
	copy(a.RPIDHash[:], in[:32])
	a.Flags = in[32]
	a.SignCount = binary.BigEndian.Uint32(in[33:37])
	if a.BackedUp() && !a.BackupEligible() {
		return AuthData{}, ErrAuthData
	}
	rest := in[37:]
	if a.Flags&flagAT != 0 {
		var err error
		if rest, err = a.attested(rest); err != nil {
			return AuthData{}, err
		}
	}
	if a.Flags&flagED != 0 {
		ext, after, err := decodeFirst(rest)
		if err != nil || ext.kind != kindMap {
			return AuthData{}, ErrAuthData
		}
		rest = after
	}
	if len(rest) != 0 {
		return AuthData{}, ErrAuthData
	}
	return a, nil
}

func (a *AuthData) attested(in []byte) ([]byte, error) {
	if len(in) < 18 {
		return nil, ErrAuthData
	}
	copy(a.AAGUID[:], in[:16])
	n := int(binary.BigEndian.Uint16(in[16:18]))
	in = in[18:]
	if n == 0 || n > maxCredentialID || len(in) < n {
		return nil, ErrAuthData
	}
	a.CredentialID = slices.Clone(in[:n])
	in = in[n:]
	key, rest, err := decodeFirst(in)
	if err != nil {
		return nil, ErrAuthData
	}
	pub, err := publicKeyOf(key)
	if err != nil {
		return nil, err
	}
	a.PublicKey, a.PublicKeyCOSE = pub, slices.Clone(key.raw)
	return rest, nil
}
