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
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"sort"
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
	// Audience is the request the assertion is for, as Audience writes it: the method, the path and the canonical query. An
	// assertion for one request is refused at another.
	Audience string `json:"aud"`
	// BodyDigest is BodyDigest of the exact bytes of the request's body (of no bytes when it has none), and IdempotencyKey the
	// request's Idempotency-Key header when it has one: the server refuses a request whose body or key is not the one the Station
	// signed, so an assertion captured in flight cannot be used for a changed request.
	BodyDigest     string `json:"bd"`
	IdempotencyKey string `json:"ik,omitempty"`
	// IssuedAt and Expires are Unix seconds.
	IssuedAt int64 `json:"iat"`
	Expires  int64 `json:"exp"`
	// ID is unique; a server accepts each once.
	ID string `json:"jti"`
	// Type says whose assertion it is when it is not a Station's: TypeRole for a replica of a role server. A Station's assertion has
	// none, and a server refuses the assertion of one kind at the routes of the other, whatever else it holds.
	Type string `json:"typ,omitempty"`
	// NewKey, in the assertion of a rotation, is the public key the Station moves to, so the old key vouches for exactly that key.
	NewKey string `json:"new_key,omitempty"`
}

// TypeRole is the Type of an assertion of a replica of a role server.
const TypeRole = "role"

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

// Request is a request as an assertion binds it: everything of it the server can change its effect with. It is defined here and
// nowhere else, so the Station that signs it and the server that checks it agree.
type Request struct {
	// Method is the HTTP method, Path the escaped path and RawQuery the query as sent.
	Method, Path, RawQuery string
	// IdempotencyKey is the Idempotency-Key header, "" when the request has none.
	IdempotencyKey string
	// Body is the exact bytes of the body, nil when there is none.
	Body []byte
}

// ErrQuery is a query that is not a valid one: no request of a Station has one.
var ErrQuery = errors.New("stationkey: the query is not valid")

// CanonicalQuery is a query in its one written form: the names in order, the values of a name in order, all percent-encoded as
// url.Values.Encode does. Two queries that ask the same are one text, so a Station and the server need not agree on the order.
func CanonicalQuery(raw string) (string, error) {
	values, err := url.ParseQuery(raw)
	if err != nil {
		return "", ErrQuery
	}
	for _, v := range values {
		sort.Strings(v)
	}
	return values.Encode(), nil
}

// Audience is the text an assertion names for a request: the method, a space, the path, and when there is a query a question mark
// and the canonical query.
func Audience(method, path, rawQuery string) (string, error) {
	q, err := CanonicalQuery(rawQuery)
	if err != nil {
		return "", err
	}
	if q != "" {
		path += "?" + q
	}
	return method + " " + path, nil
}

// BodyDigest is the SHA-256 digest of a body, in URL-safe base64: of no bytes when there is no body.
func BodyDigest(body []byte) string {
	sum := sha256.Sum256(body)
	return b64().EncodeToString(sum[:])
}

// Binding is the claims that bind a request: its audience, its body digest and its idempotency key.
func Binding(r Request) (audience, digest, key string, err error) {
	audience, err = Audience(r.Method, r.Path, r.RawQuery)
	return audience, BodyDigest(r.Body), r.IdempotencyKey, err
}

// BindsBody says whether the assertion was signed for these exact bytes of body.
func (c Claims) BindsBody(body []byte) bool { return c.BodyDigest == BodyDigest(body) }

// BindsKey says whether the assertion was signed for this Idempotency-Key header ("" for none).
func (c Claims) BindsKey(key string) bool { return c.IdempotencyKey == key }

// New makes an assertion of a Station for an operation, valid from now for life, with a new unique id. The request it binds is
// the audience given with no body and no idempotency key.
func New(key ed25519.PrivateKey, org, station uuid.UUID, version int32, audience string, now time.Time, life time.Duration) (string, error) {
	return sign(key, org, station, version, audience, BodyDigest(nil), "", now, life)
}

// NewFor makes an assertion of a Station for a request, binding its method, path, canonical query, body and idempotency key.
func NewFor(key ed25519.PrivateKey, org, station uuid.UUID, version int32, r Request, now time.Time, life time.Duration) (string, error) {
	audience, digest, idem, err := Binding(r)
	if err != nil {
		return "", err
	}
	return sign(key, org, station, version, audience, digest, idem, now, life)
}

func sign(key ed25519.PrivateKey, org, station uuid.UUID, version int32, audience, digest, idem string, now time.Time, life time.Duration) (string, error) {
	jti, err := Random(16)
	if err != nil {
		return "", err
	}
	return Sign(key, Claims{
		Issuer: station.String(), Subject: station.String(), Organization: org.String(), KeyVersion: version, Audience: audience,
		BodyDigest: digest, IdempotencyKey: idem, IssuedAt: now.Unix(), Expires: now.Add(life).Unix(), ID: jti,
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
	case c.Expires <= c.IssuedAt || lifetimeExceeds(c.IssuedAt, c.Expires, life):
		return c, ErrLifetime
	case c.IssuedAt > n+skew, !now.Before(AcceptedUntil(c, l)):
		return c, ErrSkew
	}
	return c, nil
}

// lifetimeExceeds says whether exp, which is above iat, is more than life seconds after it. The numbers are a Station's choice, so
// the difference may not fit: that is a lifetime above any limit.
func lifetimeExceeds(iat, exp, life int64) bool {
	if iat < 0 && exp > math.MaxInt64+iat {
		return true
	}
	return exp-iat > life
}

// AcceptedUntil is the instant from which an assertion is no longer accepted: the end of the second its expiry and the skew reach,
// so a server accepts it while its clock reads before this, at any fraction of a second. It is the one cutoff of acceptance, which
// Verify and KeepUntil share; it is meaningful for an assertion Verify has not refused for its lifetime.
func AcceptedUntil(c Claims, l Limits) time.Time {
	return time.Unix(c.Expires, 0).Add(l.MaxSkew + time.Second)
}

// KeepUntil is how long a server must remember an assertion's id to refuse it a second time: until no server could accept it, which
// is AcceptedUntil on the clock of the server that accepted it and, on the clock of another server that removes the memory, the
// same instant and the inter-server skew budget more. The budget is MaxSkew: the servers of a cell are held to clocks that differ
// by less than the skew a Station's clock may have, which is also what the Station's request is checked against. The memory of a
// server and the record in the database both keep an assertion until this, and drop it when their own clock has passed it.
func KeepUntil(c Claims, l Limits) time.Time { return AcceptedUntil(c, l).Add(l.MaxSkew) }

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

// ErrKey is a public key that is not 32 bytes of URL-safe base64, or not a key a Station may hold: see ValidKey.
var ErrKey = errors.New("stationkey: the public key is not a key a Station may hold")

// smallOrder says whether y, a y coordinate in the 32 bytes' little-endian form with the sign bit clear, is one of the points of Ed25519
// whose order divides 8 (the identity, its negative, and the points of order 4 and 8). A key on one lets anyone sign for it: with
// the identity, a signature made of the base point and the number one verifies for every message. The sign of such a point does
// not matter, so a key is refused whichever its sign bit is (for the identity and its negative, a set sign bit is not canonical).
func smallOrder(y [32]byte) bool {
	switch hex.EncodeToString(y[:]) {
	case "0100000000000000000000000000000000000000000000000000000000000000", // the identity
		"ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", // its negative
		"0000000000000000000000000000000000000000000000000000000000000000", // order 4
		"26e8958fc2b227b045c3f489f2ef98f0d5dfac05d3c63339b13802886d53fc05", // order 8
		"c7176a703d4dd84fba3c0b760d10670f2a2053fa2c39ccc64ec7fd7792ac037a": // order 8
		return true
	}
	return false
}

// belowPrime says whether y, in the same form, is below the prime of the field, 2^255 - 19: its canonical range, in which a point has
// one encoding.
func belowPrime(y [32]byte) bool {
	var p [32]byte
	p[0] = 0xed
	for i := 1; i < 31; i++ {
		p[i] = 0xff
	}
	p[31] = 0x7f
	for i := len(y) - 1; i >= 0; i-- { // from the most significant byte
		if y[i] != p[i] {
			return y[i] < p[i]
		}
	}
	return false // equal to the prime
}

// ValidKey says whether a public key is one a Station may hold: 32 bytes, the y coordinate in its canonical form (below 2^255-19:
// the same point has no second encoding), and not a point of small order. Whether it is a point of the curve at all is what the
// verification of a signature under it says.
func ValidKey(k []byte) bool {
	if len(k) != ed25519.PublicKeySize {
		return false
	}
	var y [32]byte
	copy(y[:], k)
	y[31] &^= 0x80
	return belowPrime(y) && !smallOrder(y)
}

// DecodeKey reads a public key and refuses one that is not valid (ValidKey).
func DecodeKey(s string) (ed25519.PublicKey, error) {
	b, err := b64().Strict().DecodeString(s)
	if err != nil || !ValidKey(b) {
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
	return err == nil && ValidKey(key) && ed25519.Verify(key, proofMessage("join", code, EncodeKey(key)), sig)
}

// RotateProof shows, when rotating, that the Station holds the new key: it signs the assertion the old key signed.
func RotateProof(newKey ed25519.PrivateKey, assertion string) string {
	return b64().EncodeToString(ed25519.Sign(newKey, proofMessage("rotate", assertion, EncodeKey(publicOf(newKey)))))
}

// VerifyRotateProof checks a RotateProof.
func VerifyRotateProof(newKey ed25519.PublicKey, assertion, proof string) bool {
	sig, err := b64().Strict().DecodeString(proof)
	return err == nil && ValidKey(newKey) && ed25519.Verify(newKey, proofMessage("rotate", assertion, EncodeKey(newKey)), sig)
}

// RoleRotateProof is the RotateProof of a replica of a role server: it signs another message, so a proof made for a Station's rotation
// is no proof for a replica's, and the reverse.
func RoleRotateProof(newKey ed25519.PrivateKey, assertion string) string {
	return b64().EncodeToString(ed25519.Sign(newKey, proofMessage("role-rotate", assertion, EncodeKey(publicOf(newKey)))))
}

// VerifyRoleRotateProof checks a RoleRotateProof.
func VerifyRoleRotateProof(newKey ed25519.PublicKey, assertion, proof string) bool {
	sig, err := b64().Strict().DecodeString(proof)
	return err == nil && ValidKey(newKey) && ed25519.Verify(newKey, proofMessage("role-rotate", assertion, EncodeKey(newKey)), sig)
}

func proofMessage(kind, bound, key string) []byte {
	sum := sha256.Sum256([]byte(bound))
	prefix := "launchway-station-"
	if kind == "role-rotate" {
		prefix = "launchway-"
	}
	return []byte(prefix + kind + "\n" + b64().EncodeToString(sum[:]) + "\n" + key)
}
