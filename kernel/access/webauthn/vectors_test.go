package webauthn

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

// vector is one of the test vectors of the WebAuthn specification (Level 3, §16), copied into testdata/vectors.json: a
// registration and an authentication made by an authenticator whose keys the specification derives, for the relying party
// example.org at the origin https://example.org.
type vector struct {
	Registration struct {
		Challenge, ClientDataJSON, AttestationObject, CredentialID, AAGUID string
	}
	Authentication struct {
		Challenge, ClientDataJSON, AuthenticatorData, Signature string
	}
}

func (v *vector) UnmarshalJSON(b []byte) error {
	var raw struct {
		Registration   map[string]string `json:"registration"`
		Authentication map[string]string `json:"authentication"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	r, a := raw.Registration, raw.Authentication
	v.Registration.Challenge, v.Registration.ClientDataJSON, v.Registration.AttestationObject = r["challenge"], r["clientDataJSON"], r["attestationObject"]
	v.Registration.CredentialID, v.Registration.AAGUID = r["credential_id"], r["aaguid"]
	v.Authentication.Challenge, v.Authentication.ClientDataJSON = a["challenge"], a["clientDataJSON"]
	v.Authentication.AuthenticatorData, v.Authentication.Signature = a["authenticatorData"], a["signature"]
	return nil
}

func vectors(t testing.TB) map[string]vector {
	t.Helper()
	data, err := os.ReadFile("testdata/vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]vector{}
	if err = json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if len(out) != 9 {
		t.Fatalf("%d vectors", len(out))
	}
	return out
}

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func exampleOrg(t testing.TB) RelyingParty {
	t.Helper()
	rp, err := NewRelyingParty("https://example.org")
	if err != nil {
		t.Fatal(err)
	}
	return rp
}

// Every attestation object of the specification is canonical CBOR this reader takes, and its authenticator data reads back the
// credential id, the AAGUID and the hash of the RP ID the vector states; the ES384 key is refused, because the algorithms are
// pinned.
func TestTheSpecificationsAttestationObjectsParse(t *testing.T) {
	rpHash := sha256.Sum256([]byte("example.org"))
	for name, v := range vectors(t) {
		att, err := decodeAll(unhex(t, v.Registration.AttestationObject))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		raw, _ := att.get("authData")
		auth, err := ParseAuthData(raw.bytes)
		if name == "packed-es384" {
			if !errors.Is(err, ErrKey) {
				t.Errorf("%s: an ES384 key was read: %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !bytes.Equal(auth.CredentialID, unhex(t, v.Registration.CredentialID)) || !bytes.Equal(auth.AAGUID[:], unhex(t, v.Registration.AAGUID)) || auth.RPIDHash != rpHash {
			t.Errorf("%s: the attested credential data does not read back", name)
		}
	}
}

// The registrations of the specification, verified as this installation verifies one: each stops at the step the vector fails
// (the client data of a cross-origin or embedded ceremony, user verification the vector did not perform, an attestation format
// other than "none", an algorithm that is not pinned).
func TestTheSpecificationsRegistrationsStopWhereTheyShould(t *testing.T) {
	want := map[string]error{
		"none-es256": ErrUserVerification, "none-es256-crossOrigin": ErrClientData, "none-es256-topOrigin": ErrClientData,
		"none-es256-long-credential-id": ErrUserVerification, "packed-eddsa": ErrUserVerification, "packed-es256": ErrAttestation,
		"packed-es384": ErrKey, "packed-rs256": ErrAttestation, "packed-self-es256": ErrAttestation,
	}
	rp := exampleOrg(t)
	for name, v := range vectors(t) {
		_, err := rp.VerifyRegistration(unhex(t, v.Registration.Challenge), Registration{
			ClientDataJSON: unhex(t, v.Registration.ClientDataJSON), AttestationObject: unhex(t, v.Registration.AttestationObject),
		})
		if !errors.Is(err, want[name]) {
			t.Errorf("%s: %v, want %v", name, err, want[name])
		}
	}
}

// storedOf is the credential a vector registered, as it would be stored.
func storedOf(t testing.TB, v vector) (Stored, bool) {
	t.Helper()
	att, err := decodeAll(unhex(t, v.Registration.AttestationObject))
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := att.get("authData")
	auth, err := ParseAuthData(raw.bytes)
	if err != nil {
		return Stored{}, false
	}
	return Stored{PublicKeyCOSE: auth.PublicKeyCOSE, SignCount: auth.SignCount, BackupEligible: auth.BackupEligible()}, true
}

// The signature of every authentication of the specification verifies with the key of its registration, for each pinned
// algorithm, and does not once one bit of the signed bytes or of the signature changes.
func TestTheSpecificationsSignaturesVerify(t *testing.T) {
	for name, v := range vectors(t) {
		stored, ok := storedOf(t, v)
		if !ok {
			continue
		}
		key, err := ParsePublicKey(stored.PublicKeyCOSE)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		cd := unhex(t, v.Authentication.ClientDataJSON)
		hash := sha256.Sum256(cd)
		signed := append(unhex(t, v.Authentication.AuthenticatorData), hash[:]...)
		sig := unhex(t, v.Authentication.Signature)
		if err = key.Verify(signed, sig); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		for i, b := range [][]byte{bytes.Clone(signed), bytes.Clone(sig)} {
			b[len(b)/2] ^= 0x01
			s, g := signed, sig
			if i == 0 {
				s = b
			} else {
				g = b
			}
			if !errors.Is(key.Verify(s, g), ErrSignature) {
				t.Errorf("%s: a changed bit still verified", name)
			}
		}
	}
	if n := len(vectors(t)); n != 9 {
		t.Fatal(n)
	}
}

// The authentications of the specification, verified as this installation verifies one: the two that perform user verification
// pass, the others stop at the step they fail.
func TestTheSpecificationsAuthenticationsStopWhereTheyShould(t *testing.T) {
	want := map[string]error{
		"none-es256": ErrUserVerification, "none-es256-crossOrigin": ErrClientData, "none-es256-topOrigin": ErrClientData,
		"none-es256-long-credential-id": nil, "packed-eddsa": ErrUserVerification, "packed-es256": nil,
		"packed-rs256": ErrUserVerification, "packed-self-es256": ErrUserVerification,
	}
	rp := exampleOrg(t)
	for name, v := range vectors(t) {
		stored, ok := storedOf(t, v)
		if !ok {
			continue
		}
		_, err := rp.VerifyAssertion(unhex(t, v.Authentication.Challenge), Assertion{
			ClientDataJSON: unhex(t, v.Authentication.ClientDataJSON), AuthenticatorData: unhex(t, v.Authentication.AuthenticatorData), Signature: unhex(t, v.Authentication.Signature),
		}, stored)
		if !errors.Is(err, want[name]) || (want[name] == nil) != (err == nil) {
			t.Errorf("%s: %v, want %v", name, err, want[name])
		}
	}
}

// An authentication of the specification that passes is refused for every other relying party, origin, challenge, ceremony type,
// backup eligibility and signature counter.
func TestAnAuthenticationThatPassesIsRefusedForAnythingElse(t *testing.T) {
	v := vectors(t)["packed-es256"]
	stored, _ := storedOf(t, v)
	challenge := unhex(t, v.Authentication.Challenge)
	a := Assertion{ClientDataJSON: unhex(t, v.Authentication.ClientDataJSON), AuthenticatorData: unhex(t, v.Authentication.AuthenticatorData), Signature: unhex(t, v.Authentication.Signature)}
	rp := exampleOrg(t)
	if _, err := rp.VerifyAssertion(challenge, a, stored); err != nil {
		t.Fatal(err)
	}
	other := []struct {
		name string
		rp   RelyingParty
		ch   []byte
		s    Stored
		want error
	}{
		{"another RP ID", RelyingParty{ID: "example.com", Origin: rp.Origin}, challenge, stored, ErrRPID},
		{"another origin", RelyingParty{ID: rp.ID, Origin: "https://example.org:8443"}, challenge, stored, ErrClientData},
		{"another challenge", rp, append(bytes.Clone(challenge[1:]), 0), stored, ErrClientData},
		{"no challenge", rp, nil, stored, ErrClientData},
		{"another backup eligibility", rp, challenge, Stored{PublicKeyCOSE: stored.PublicKeyCOSE, BackupEligible: !stored.BackupEligible}, ErrBackup},
		{"a counter that would fall", rp, challenge, Stored{PublicKeyCOSE: stored.PublicKeyCOSE, BackupEligible: stored.BackupEligible, SignCount: 1}, ErrCounter},
	}
	for _, o := range other {
		if _, err := o.rp.VerifyAssertion(o.ch, a, o.s); !errors.Is(err, o.want) {
			t.Errorf("%s: %v, want %v", o.name, err, o.want)
		}
	}
	bad := bytes.Clone(a.Signature)
	bad[10] ^= 0x01
	if _, err := rp.VerifyAssertion(challenge, Assertion{ClientDataJSON: a.ClientDataJSON, AuthenticatorData: a.AuthenticatorData, Signature: bad}, stored); !errors.Is(err, ErrSignature) {
		t.Errorf("a changed signature: %v", err)
	}
	created := bytes.Replace(a.ClientDataJSON, []byte(`"webauthn.get"`), []byte(`"webauthn.create"`), 1)
	if _, err := rp.VerifyAssertion(challenge, Assertion{ClientDataJSON: created, AuthenticatorData: a.AuthenticatorData, Signature: a.Signature}, stored); !errors.Is(err, ErrClientData) {
		t.Errorf("the client data of a registration: %v", err)
	}
	if _, err := rp.VerifyAssertion(challenge, a, Stored{PublicKeyCOSE: []byte{0xa0}}); !errors.Is(err, ErrKey) {
		t.Errorf("a stored key that is not one: %v", err)
	}
}

// The relying party is an https origin with nothing but a host and a port, and its RP ID is its host. The host is a lower-case
// DNS name whose last label starts with a letter (so no browser reads it as an address), and the port is written as a browser
// writes it. For local development, https://localhost with a port is accepted.
func TestARelyingPartyIsAnHTTPSOriginAndItsHost(t *testing.T) {
	for _, good := range []string{"https://localhost:8443", "https://localhost", "https://xn--bcher-kva.example", "https://a-b.c1.example:1"} {
		if _, err := NewRelyingParty(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	rp, err := NewRelyingParty("https://launchway.example.com:8443")
	if err != nil || rp.ID != "launchway.example.com" || rp.Origin != "https://launchway.example.com:8443" {
		t.Errorf("%+v %v", rp, err)
	}
	for _, bad := range []string{"", "http://example.org", "https://example.org/", "https://example.org/x", "https://user@example.org", "https://Example.org", "https://example.org?x", "https://", "example.org", "https://example.org#a",
		"https://example.org:443", "https://example.org.", "https://192.0.2.1", "https://[2001:db8::1]", "https://[2001:db8::1]:8443",
		"https://example.org:0443", "https://example.org:", "https://example.org:99999", "https://example.org:0", "https://a..b",
		"https://1.2.3", "https://0x7f.1", "https://example.123", "https://_", "https://-a.example", "https://a-.example",
		"https://exa_mple.org", "https://" + strings.Repeat("a", 64) + ".example"} {
		if _, err := NewRelyingParty(bad); !errors.Is(err, ErrRelyingParty) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
