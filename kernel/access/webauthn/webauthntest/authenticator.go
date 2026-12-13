// Package webauthntest is a software authenticator for tests: it makes passkeys and answers the two ceremonies the way a browser
// and an authenticator would, for one origin, so the identity part's tests run every check of a real ceremony. It is for tests
// only; nothing outside a test imports it.
package webauthntest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"math/big"
)

// Authenticator holds passkeys for one origin and RP ID.
type Authenticator struct {
	Origin string
	RPID   string
	// UserVerified, when false, answers without the UV flag; Present, when false, without the UP flag.
	UserVerified, Present bool
	// Counter, when set, makes every passkey count its signatures; otherwise they count none (as synced passkeys do).
	Counter bool
	// BackupEligible sets the BE flag on what the passkeys say.
	BackupEligible bool
	// IDBytes, when from 1 to 1023, is the length of the credential ids it makes; otherwise they are 32 bytes.
	IDBytes uint16
}

// New makes an authenticator that verifies its user, for the origin and RP ID.
func New(origin, rpID string) *Authenticator {
	return &Authenticator{Origin: origin, RPID: rpID, UserVerified: true, Present: true}
}

// Passkey is a passkey the authenticator made: an ES256 key, its credential id and the user handle it was made for.
type Passkey struct {
	ID         []byte
	UserHandle []byte
	key        *ecdsa.PrivateKey
	count      uint32
}

// Registration is the answer to a registration, as a browser encodes it.
type Registration struct {
	ID       string               `json:"id"`
	RawID    string               `json:"rawId"`
	Type     string               `json:"type"`
	Response RegistrationResponse `json:"response"`
}

// RegistrationResponse is the response member of a registration.
type RegistrationResponse struct {
	ClientDataJSON    string `json:"clientDataJSON"`
	AttestationObject string `json:"attestationObject"`
}

// Assertion is the answer to a sign-in, as a browser encodes it.
type Assertion struct {
	ID       string            `json:"id"`
	RawID    string            `json:"rawId"`
	Type     string            `json:"type"`
	Response AssertionResponse `json:"response"`
}

// AssertionResponse is the response member of an assertion.
type AssertionResponse struct {
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
	UserHandle        string `json:"userHandle"`
}

// idBytes is the length of the credential ids the authenticator makes unless IDBytes says otherwise.
const idBytes = 32

func (a *Authenticator) idLength() uint16 {
	if a.IDBytes > 0 && a.IDBytes <= 1023 {
		return a.IDBytes
	}
	return idBytes
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// Register makes a passkey for the user handle and answers a registration of the challenge (base64url, as the options carry it).
func (a *Authenticator) Register(challenge string, userHandle []byte) (*Passkey, Registration, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, Registration{}, err
	}
	id := make([]byte, a.idLength())
	if _, err = rand.Read(id); err != nil {
		return nil, Registration{}, err
	}
	p := &Passkey{ID: id, UserHandle: append([]byte(nil), userHandle...), key: key}
	cd := a.clientData("webauthn.create", challenge)
	auth := a.authData(p, true)
	att := mapOf(textKey("fmt"), text("none"), textKey("attStmt"), mapOf(), textKey("authData"), byteString(auth))
	reg := Registration{ID: b64(id), RawID: b64(id), Type: "public-key", Response: RegistrationResponse{ClientDataJSON: b64(cd), AttestationObject: b64(att)}}
	return p, reg, nil
}

// Reregister answers a registration of the challenge with a passkey made before: the same credential id and key, as a
// misbehaving authenticator (or an attacker replaying one) would.
func (a *Authenticator) Reregister(challenge string, p *Passkey) Registration {
	cd := a.clientData("webauthn.create", challenge)
	att := mapOf(textKey("fmt"), text("none"), textKey("attStmt"), mapOf(), textKey("authData"), byteString(a.authData(p, true)))
	return Registration{ID: b64(p.ID), RawID: b64(p.ID), Type: "public-key", Response: RegistrationResponse{ClientDataJSON: b64(cd), AttestationObject: b64(att)}}
}

// SetCount sets the passkey's signature counter, for a test of a counter that goes back.
func (p *Passkey) SetCount(n uint32) { p.count = n }

// Assert answers a sign-in of the challenge with the passkey.
func (a *Authenticator) Assert(challenge string, p *Passkey) (Assertion, error) {
	if p == nil {
		return Assertion{}, errors.New("webauthntest: no passkey")
	}
	if a.Counter {
		p.count++
	}
	cd := a.clientData("webauthn.get", challenge)
	auth := a.authData(p, false)
	hash := sha256.Sum256(cd)
	sig, err := ecdsa.SignASN1(rand.Reader, p.key, sha(append(append([]byte(nil), auth...), hash[:]...)))
	if err != nil {
		return Assertion{}, err
	}
	return Assertion{ID: b64(p.ID), RawID: b64(p.ID), Type: "public-key", Response: AssertionResponse{
		ClientDataJSON: b64(cd), AuthenticatorData: b64(auth), Signature: b64(sig), UserHandle: b64(p.UserHandle),
	}}, nil
}

func sha(b []byte) []byte {
	h := sha256.Sum256(b)
	return h[:]
}

func (a *Authenticator) clientData(typ, challenge string) []byte {
	out, err := json.Marshal(struct {
		Type        string `json:"type"`
		Challenge   string `json:"challenge"`
		Origin      string `json:"origin"`
		CrossOrigin bool   `json:"crossOrigin"`
	}{typ, challenge, a.Origin, false})
	if err != nil {
		return nil
	}
	return out
}

func (a *Authenticator) authData(p *Passkey, attested bool) []byte {
	rp := sha256.Sum256([]byte(a.RPID))
	out := append([]byte(nil), rp[:]...)
	var flags byte
	if a.Present {
		flags |= 0x01
	}
	if a.UserVerified {
		flags |= 0x04
	}
	if a.BackupEligible {
		flags |= 0x08
	}
	if attested {
		flags |= 0x40
	}
	out = append(out, flags)
	out = binary.BigEndian.AppendUint32(out, p.count)
	if attested {
		out = append(out, make([]byte, 16)...)
		out = binary.BigEndian.AppendUint16(out, a.idLength())
		out = append(out, p.ID...)
		out = append(out, coseKey(&p.key.PublicKey)...)
	}
	return out
}

// coseKey is the canonical COSE form of a P-256 public key.
func coseKey(pub *ecdsa.PublicKey) []byte {
	point, err := pub.Bytes()
	if err != nil || len(point) != 65 {
		return nil
	}
	return mapOf(integer(1), integer(2), integer(3), integer(-7), integer(-1), integer(1), integer(-2), byteString(point[1:33]), integer(-3), byteString(point[33:]))
}

// A few canonical CBOR encodings, enough for an attestation object and a COSE key.

func head(major byte, n uint64) []byte {
	switch {
	case n < 24:
		return []byte{major<<5 | byte(n)}
	case n < 1<<8:
		return []byte{major<<5 | 24, byte(n)}
	case n <= math.MaxUint16:
		return binary.BigEndian.AppendUint16([]byte{major<<5 | 25}, uint16(n))
	}
	return nil
}

func integer(n int64) []byte {
	if n >= 0 {
		return head(0, uint64(n))
	}
	return head(1, new(big.Int).Sub(big.NewInt(-1), big.NewInt(n)).Uint64())
}

func byteString(b []byte) []byte { return append(head(2, uint64(len(b))), b...) }
func text(s string) []byte       { return append(head(3, uint64(len(s))), s...) }
func textKey(s string) []byte    { return text(s) }

// mapOf encodes keys and values given in canonical order.
func mapOf(kv ...[]byte) []byte {
	out := head(5, uint64(len(kv)/2))
	for _, e := range kv {
		out = append(out, e...)
	}
	return out
}
