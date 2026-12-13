// Package webauthn verifies the two WebAuthn ceremonies (Web Authentication, Level 3, §7.1 and §7.2) for one relying party:
// the registration of a passkey and an assertion made with one. It is written on the standard library alone (its CBOR reader
// reads only the canonical form a WebAuthn structure needs), takes no options that weaken a check, and holds every ceremony
// to user verification and to the attestation format "none": the passkey's maker is not verified, and the AAGUID an
// authenticator states is kept as it said, never trusted.
package webauthn

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"unicode/utf8"
)

// The refusals of a ceremony, in the order the checks run. A caller answers each the same way (the ceremony failed); the
// distinction is for tests and the record.
var (
	// ErrClientData: the client data is not JSON of the ceremony's type, or names another challenge, origin or a cross-origin
	// or embedded context.
	ErrClientData = errors.New("webauthn: the client data does not match the ceremony")
	// ErrRPID: the authenticator data is for another relying party.
	ErrRPID = errors.New("webauthn: the authenticator data is for another relying party")
	// ErrUserPresence and ErrUserVerification: the authenticator did not test that a user was present, or did not verify them.
	ErrUserPresence     = errors.New("webauthn: the user was not present")
	ErrUserVerification = errors.New("webauthn: the user was not verified")
	// ErrAttestation: the attestation object is not the format "none" with an empty statement, or carries no credential.
	ErrAttestation = errors.New("webauthn: the attestation is not accepted")
	// ErrBackup: the backup eligibility of a credential changed, which a credential's cannot.
	ErrBackup = errors.New("webauthn: the backup eligibility of the credential changed")
	// ErrCounter: the signature counter did not grow, a sign of a cloned authenticator.
	ErrCounter = errors.New("webauthn: the signature counter did not grow")
)

// maxClientData is the longest client data read.
const maxClientData = 4096

// RelyingParty is the one relying party of the installation: its RP ID (a host) and the one origin its ceremonies come from.
type RelyingParty struct {
	ID     string
	Origin string
}

// ErrRelyingParty means a relying party cannot be made: the origin is not https://host[:port] with nothing else, or the RP ID is
// not its host.
var ErrRelyingParty = errors.New("webauthn: the origin or the RP ID is not accepted")

// NewRelyingParty makes the relying party of an origin such as https://launchway.example.com: the RP ID is its host. The origin
// must be the one spelling a browser sends: https, a lower-case DNS name whose last label starts with a letter (so no browser
// reads it as an IPv4 address), no trailing dot, and either no port or one from 1 to 65535 written without leading zeros and
// other than 443. https://localhost, with or without a port, is such a name, for local development.
func NewRelyingParty(origin string) (RelyingParty, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil || u.Opaque != "" {
		return RelyingParty{}, ErrRelyingParty
	}
	host, port, hasPort := strings.Cut(u.Host, ":")
	if u.String() != origin || !dnsName(host) || hasPort && !browserPort(port) {
		return RelyingParty{}, ErrRelyingParty
	}
	return RelyingParty{ID: host, Origin: origin}, nil
}

// dnsName says whether a host is a lower-case DNS name of letters, digits and inner hyphens, in labels of 1 to 63 characters, at
// most 253 in all, whose last label starts with a letter.
func dnsName(host string) bool {
	if host == "" || len(host) > 253 {
		return false
	}
	labels := strings.Split(host, ".")
	for _, l := range labels {
		if len(l) == 0 || len(l) > 63 || l[0] == '-' || l[len(l)-1] == '-' {
			return false
		}
		for i := range len(l) {
			c := l[i]
			if (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '-' {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	return last[0] >= 'a' && last[0] <= 'z'
}

// browserPort says whether a port is written as a browser writes it in an origin: 1 to 65535, no leading zero, and not 443,
// which a browser leaves out.
func browserPort(port string) bool {
	if port == "" || len(port) > 5 || port[0] == '0' {
		return false
	}
	n := 0
	for i := range len(port) {
		if port[i] < '0' || port[i] > '9' {
			return false
		}
		n = n*10 + int(port[i]-'0')
	}
	return n <= 65535 && n != 443
}

// Registration is what a browser sends back from navigator.credentials.create.
type Registration struct {
	ClientDataJSON    []byte
	AttestationObject []byte
}

// Credential is a registered credential: what is stored.
type Credential struct {
	ID             []byte
	PublicKeyCOSE  []byte
	Alg            int64
	SignCount      uint32
	AAGUID         [16]byte
	BackupEligible bool
	BackedUp       bool
}

// VerifyRegistration runs §7.1 of the specification for a registration made with the challenge: the steps the architecture page
// lists, in their order. It returns the credential to store; the caller checks that its id is not registered already (step 27).
func (rp RelyingParty) VerifyRegistration(challenge []byte, r Registration) (Credential, error) {
	// Steps 5 to 10: the client data.
	if err := rp.clientData(r.ClientDataJSON, "webauthn.create", challenge); err != nil {
		return Credential{}, err
	}
	// Step 12: the attestation object, a canonical CBOR map of exactly fmt, attStmt and authData.
	format, stmt, raw, err := attestationObject(r.AttestationObject)
	if err != nil {
		return Credential{}, err
	}
	auth, err := ParseAuthData(raw)
	if err != nil {
		return Credential{}, err
	}
	// Steps 13 to 17: the relying party, presence, verification and backup flags.
	if err = rp.flags(auth); err != nil {
		return Credential{}, err
	}
	// Steps 19 and 26: a credential of a pinned algorithm (ParseAuthData refuses any other) and an id of at most 1023 bytes.
	if auth.Flags&flagAT == 0 || len(auth.CredentialID) == 0 {
		return Credential{}, ErrAttestation
	}
	// Steps 22 and 23: the format "none", whose statement is empty. Steps 24 and 25 (trust in the attestation) do not apply.
	if format != "none" || len(stmt.keys) != 0 {
		return Credential{}, ErrAttestation
	}
	return Credential{
		ID: auth.CredentialID, PublicKeyCOSE: auth.PublicKeyCOSE, Alg: auth.PublicKey.Alg, SignCount: auth.SignCount,
		AAGUID: auth.AAGUID, BackupEligible: auth.BackupEligible(), BackedUp: auth.BackedUp(),
	}, nil
}

// attestationObject reads an attestation object: a canonical CBOR map of exactly fmt (a text), attStmt (a map) and authData (a
// byte string).
func attestationObject(in []byte) (string, value, []byte, error) {
	att, err := decodeAll(in)
	if err != nil || att.kind != kindMap || len(att.keys) != 3 {
		return "", value{}, nil, ErrAttestation
	}
	format, okf := att.get("fmt")
	stmt, oks := att.get("attStmt")
	raw, oka := att.get("authData")
	if !okf || !oks || !oka || format.kind != kindText || stmt.kind != kindMap || raw.kind != kindBytes {
		return "", value{}, nil, ErrAttestation
	}
	return format.text, stmt, raw.bytes, nil
}

// Assertion is what a browser sends back from navigator.credentials.get.
type Assertion struct {
	ClientDataJSON    []byte
	AuthenticatorData []byte
	Signature         []byte
}

// Stored is what was stored of the credential an assertion names.
type Stored struct {
	PublicKeyCOSE  []byte
	SignCount      uint32
	BackupEligible bool
}

// Asserted is what an assertion that verified tells about its credential now.
type Asserted struct {
	SignCount uint32
	BackedUp  bool
}

// VerifyAssertion runs §7.2 of the specification for an assertion made with the challenge and the stored credential it names:
// the steps the architecture page lists, in their order. The caller has found the credential by its id and checks the user handle
// (steps 5 and 6).
func (rp RelyingParty) VerifyAssertion(challenge []byte, a Assertion, s Stored) (Asserted, error) {
	// Step 7: the stored public key.
	key, err := ParsePublicKey(s.PublicKeyCOSE)
	if err != nil {
		return Asserted{}, err
	}
	// Steps 10 to 14: the client data.
	if err = rp.clientData(a.ClientDataJSON, "webauthn.get", challenge); err != nil {
		return Asserted{}, err
	}
	auth, err := ParseAuthData(a.AuthenticatorData)
	if err != nil {
		return Asserted{}, err
	}
	// An assertion carries no attested credential data.
	if auth.Flags&flagAT != 0 {
		return Asserted{}, ErrAuthData
	}
	// Steps 15 to 18: the relying party, presence, verification, and backup eligibility unchanged.
	if err = rp.flags(auth); err != nil {
		return Asserted{}, err
	}
	if auth.BackupEligible() != s.BackupEligible {
		return Asserted{}, ErrBackup
	}
	// Steps 20 and 21: the signature over the authenticator data and the hash of the client data.
	hash := sha256.Sum256(a.ClientDataJSON)
	if err = key.Verify(append(bytes.Clone(a.AuthenticatorData), hash[:]...), a.Signature); err != nil {
		return Asserted{}, err
	}
	// Step 22: the signature counter grows, unless the authenticator keeps none (both zero).
	if (auth.SignCount != 0 || s.SignCount != 0) && auth.SignCount <= s.SignCount {
		return Asserted{}, ErrCounter
	}
	return Asserted{SignCount: auth.SignCount, BackedUp: auth.BackedUp()}, nil
}

// flags checks the hash of the RP ID, then that the user was present and verified.
func (rp RelyingParty) flags(a AuthData) error {
	want := sha256.Sum256([]byte(rp.ID))
	switch {
	case subtle.ConstantTimeCompare(a.RPIDHash[:], want[:]) != 1:
		return ErrRPID
	case !a.UserPresent():
		return ErrUserPresence
	case !a.UserVerified():
		return ErrUserVerification
	}
	return nil
}

// The members of the client data that are checked, by their exact names.
const (
	memberType        = "type"
	memberChallenge   = "challenge"
	memberOrigin      = "origin"
	memberCrossOrigin = "crossOrigin"
	memberTopOrigin   = "topOrigin"
)

func checkedMembers() []string {
	return []string{memberType, memberChallenge, memberOrigin, memberCrossOrigin, memberTopOrigin}
}

// clientData checks the client data: a JSON object of at most 4096 bytes of valid UTF-8, no member twice even in another case,
// no member that differs only in case from a checked one, of the ceremony's type, with the challenge (base64url with no padding),
// the origin of the relying party, not cross-origin, and with no top origin (not even null).
func (rp RelyingParty) clientData(raw []byte, typ string, challenge []byte) error {
	if len(raw) > maxClientData || !utf8.Valid(raw) || !json.Valid(raw) {
		return ErrClientData
	}
	m, ok := members(raw)
	if !ok {
		return ErrClientData
	}
	gotType, ok1 := textMember(m, memberType)
	gotOrigin, ok2 := textMember(m, memberOrigin)
	gotChallenge, ok3 := textMember(m, memberChallenge)
	if !ok1 || !ok2 || !ok3 || gotType != typ || gotOrigin != rp.Origin || !sameChallenge(&gotChallenge, challenge) {
		return ErrClientData
	}
	if cross, present := m[memberCrossOrigin]; present && string(cross) != "false" {
		return ErrClientData
	}
	if _, present := m[memberTopOrigin]; present {
		return ErrClientData
	}
	return nil
}

// textMember reads a member that must be a JSON string.
func textMember(m map[string]json.RawMessage, name string) (string, bool) {
	v, ok := m[name]
	if !ok || len(v) == 0 || v[0] != '"' {
		return "", false
	}
	var out string
	if err := json.Unmarshal(v, &out); err != nil {
		return "", false
	}
	return out, true
}

// members reads the top-level object of a JSON text by the exact names of its members. It refuses a text that is not an object,
// names a member twice in any case, or has a member that differs only in case from a checked one: two readers of the same bytes
// must not see two different values.
func members(raw []byte) (map[string]json.RawMessage, bool) {
	d := json.NewDecoder(bytes.NewReader(raw))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, false
	}
	out := map[string]json.RawMessage{}
	folded := map[string]bool{}
	for d.More() {
		t, err := d.Token()
		name, isName := t.(string)
		if err != nil || !isName || folded[strings.ToLower(name)] {
			return nil, false
		}
		folded[strings.ToLower(name)] = true
		for _, known := range checkedMembers() {
			if name != known && strings.EqualFold(name, known) {
				return nil, false
			}
		}
		var v json.RawMessage
		if err = d.Decode(&v); err != nil {
			return nil, false
		}
		out[name] = v
	}
	return out, true
}

// sameChallenge says whether the client data's challenge, strict base64url with no padding, is the ceremony's, in constant time.
func sameChallenge(text *string, challenge []byte) bool {
	if text == nil || len(challenge) == 0 {
		return false
	}
	got, err := base64.RawURLEncoding.Strict().DecodeString(*text)
	return err == nil && subtle.ConstantTimeCompare(got, challenge) == 1
}
