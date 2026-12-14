// Package stationkey is how a Station proves who it is: the signed assertions it sends with every request, the proof it gives when
// it joins a pool and the proof it gives when it moves to a new key. Both ends use it; it holds no state and reads no clock.
//
// A Station makes an Ed25519 key pair and keeps the private key. Every request carries an assertion: a compact JWS (RFC 7515) with
// the EdDSA algorithm whose claims name the Station, its Organization, the version of its key, the operation it is for, when it was
// made, when it ends and a unique id. The server keeps only the public key, so nothing it stores lets a Station in.
package stationkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Claims are what an assertion says.
type Claims struct {
	// Issuer and Subject are the Station's id, both, as RFC 7523 asks of a client assertion.
	Issuer  string `json:"iss"`
	Subject string `json:"sub"`
	// Organization is the id of the Station's Organization: an assertion is never valid in another.
	Organization string `json:"org"`
	// KeyVersion is the version of the Station's key that signed it: an assertion signed under a key the Station rotated away from
	// is refused, whatever its times.
	KeyVersion int32 `json:"kv"`
	// Audience is the id of the operation the assertion is for: an assertion for one operation is refused at another.
	Audience string `json:"aud"`
	// IssuedAt and Expires are Unix seconds.
	IssuedAt int64 `json:"iat"`
	Expires  int64 `json:"exp"`
	// ID is unique; a server accepts each once.
	ID string `json:"jti"`
	// NewKey, in the assertion of a rotation, is the public key the Station moves to, so the old key vouches for exactly that key.
	NewKey string `json:"new_key,omitempty"`
}

// Limits bound the times of an assertion. Both are settings of the server.
type Limits struct {
	// MaxLife is the longest an assertion may be valid for.
	MaxLife time.Duration
	// MaxSkew is how far a Station's clock may be from the server's. The server answers a refusal for skew with its own time, so
	// the Station corrects its clock and this only covers the time a request takes.
	MaxSkew time.Duration
}

// Errors of Verify. ErrSkew means the assertion's times are too far from the server's clock.
var (
	ErrMalformed = errors.New("stationkey: the assertion is not a signed token of a Station")
	ErrSignature = errors.New("stationkey: the signature does not match the Station's key")
	ErrAudience  = errors.New("stationkey: the assertion is for another operation")
	ErrSkew      = errors.New("stationkey: the assertion's times are too far from the server's clock")
	ErrLifetime  = errors.New("stationkey: the assertion is valid for longer than the server allows")
)

// b64 is the encoding of every part of an assertion, a key and a proof.
func b64() *base64.Encoding { return base64.RawURLEncoding }

// header is the one JWS header an assertion has.
const header = `{"alg":"EdDSA","typ":"JWT"}`

// maxToken bounds the length of an assertion that is read at all.
const maxToken = 2048

// Sign makes an assertion with the claims given.
func Sign(key ed25519.PrivateKey, c Claims) (string, error) {
	body, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	signed := b64().EncodeToString([]byte(header)) + "." + b64().EncodeToString(body)
	return signed + "." + b64().EncodeToString(ed25519.Sign(key, []byte(signed))), nil
}

// New makes an assertion of a Station for an operation, valid from now for life, with a new unique id.
func New(key ed25519.PrivateKey, org, station uuid.UUID, version int32, audience string, now time.Time, life time.Duration) (string, error) {
	jti, err := Random(16)
	if err != nil {
		return "", err
	}
	return Sign(key, Claims{
		Issuer: station.String(), Subject: station.String(), Organization: org.String(), KeyVersion: version, Audience: audience,
		IssuedAt: now.Unix(), Expires: now.Add(life).Unix(), ID: jti,
	})
}

// Peek reads an assertion's claims without checking the signature, to find the Station whose key verifies it. It refuses a
// token that is not a JWS of the one header, or whose claims miss the Station, the Organization, the version or the id.
func Peek(token string) (Claims, uuid.UUID, uuid.UUID, error) {
	var c Claims
	parts := strings.Split(token, ".")
	if len(token) > maxToken || len(parts) != 3 {
		return c, uuid.Nil, uuid.Nil, ErrMalformed
	}
	h, err := b64().Strict().DecodeString(parts[0])
	if err != nil || string(h) != header {
		return c, uuid.Nil, uuid.Nil, ErrMalformed
	}
	body, err := b64().Strict().DecodeString(parts[1])
	if err != nil || json.Unmarshal(body, &c) != nil {
		return c, uuid.Nil, uuid.Nil, ErrMalformed
	}
	station, err1 := uuid.Parse(c.Issuer)
	org, err2 := uuid.Parse(c.Organization)
	if err1 != nil || err2 != nil || station == uuid.Nil || org == uuid.Nil || c.Issuer != c.Subject || c.ID == "" || len(c.ID) > 128 || c.KeyVersion < 1 {
		return c, uuid.Nil, uuid.Nil, ErrMalformed
	}
	return c, org, station, nil
}

// Verify checks an assertion against the Station's public key: the signature, that it is for the operation given, and its times
// against now within the limits.
func Verify(token string, key ed25519.PublicKey, audience string, now time.Time, l Limits) (Claims, error) {
	c, _, _, err := Peek(token)
	if err != nil {
		return c, err
	}
	i := strings.LastIndex(token, ".")
	sig, err := b64().Strict().DecodeString(token[i+1:])
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, []byte(token[:i]), sig) {
		return c, ErrSignature
	}
	if c.Audience != audience {
		return c, ErrAudience
	}
	life, skew, n := int64(l.MaxLife/time.Second), int64(l.MaxSkew/time.Second), now.Unix()
	switch {
	case c.Expires <= c.IssuedAt || c.Expires-c.IssuedAt > life:
		return c, ErrLifetime
	case c.IssuedAt > n+skew, c.Expires < n-skew:
		return c, ErrSkew
	}
	return c, nil
}

// KeepUntil is how long a server must remember an assertion's id to refuse it a second time: until no clock within the skew could
// accept it.
func KeepUntil(c Claims, l Limits) time.Time { return time.Unix(c.Expires, 0).Add(l.MaxSkew) }

// Random returns n random bytes, URL-safe base64 encoded.
func Random(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return b64().EncodeToString(b), nil
}

// EncodeKey and DecodeKey write and read a public key: 32 bytes of URL-safe base64.
func EncodeKey(k ed25519.PublicKey) string { return b64().EncodeToString(k) }

// ErrKey is a public key that is not 32 bytes of URL-safe base64.
var ErrKey = errors.New("stationkey: the public key is not 32 bytes of URL-safe base64")

// DecodeKey reads a public key.
func DecodeKey(s string) (ed25519.PublicKey, error) {
	b, err := b64().Strict().DecodeString(s)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, ErrKey
	}
	return ed25519.PublicKey(b), nil
}

// JoinProof shows, when joining, that the Station holds the private key of the public key it registers. It signs the join code,
// so the proof is good for no other join.
func JoinProof(key ed25519.PrivateKey, code string) string {
	return b64().EncodeToString(ed25519.Sign(key, proofMessage("join", code, EncodeKey(publicOf(key)))))
}

// publicOf is the public half of a private key: an Ed25519 private key ends with it.
func publicOf(key ed25519.PrivateKey) ed25519.PublicKey {
	return ed25519.PublicKey(key[ed25519.SeedSize:])
}

// VerifyJoinProof checks a JoinProof.
func VerifyJoinProof(key ed25519.PublicKey, code, proof string) bool {
	sig, err := b64().Strict().DecodeString(proof)
	return err == nil && len(key) == ed25519.PublicKeySize && ed25519.Verify(key, proofMessage("join", code, EncodeKey(key)), sig)
}

// RotateProof shows, when rotating, that the Station holds the new key: it signs the assertion the old key signed.
func RotateProof(newKey ed25519.PrivateKey, assertion string) string {
	return b64().EncodeToString(ed25519.Sign(newKey, proofMessage("rotate", assertion, EncodeKey(publicOf(newKey)))))
}

// VerifyRotateProof checks a RotateProof.
func VerifyRotateProof(newKey ed25519.PublicKey, assertion, proof string) bool {
	sig, err := b64().Strict().DecodeString(proof)
	return err == nil && len(newKey) == ed25519.PublicKeySize && ed25519.Verify(newKey, proofMessage("rotate", assertion, EncodeKey(newKey)), sig)
}

func proofMessage(kind, bound, key string) []byte {
	sum := sha256.Sum256([]byte(bound))
	return []byte("launchway-station-" + kind + "\n" + b64().EncodeToString(sum[:]) + "\n" + key)
}
