package webauthntest_test

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

const origin = "https://launchway.test"

func unb64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func relyingParty(t *testing.T) webauthn.RelyingParty {
	t.Helper()
	rp, err := webauthn.NewRelyingParty(origin)
	if err != nil {
		t.Fatal(err)
	}
	return rp
}

// register makes a passkey with the authenticator and verifies its registration.
func register(t *testing.T, a *webauthntest.Authenticator, challenge []byte) (*webauthntest.Passkey, webauthn.Credential, error) {
	t.Helper()
	p, reg, err := a.Register(base64.RawURLEncoding.EncodeToString(challenge), []byte("handle"))
	if err != nil {
		t.Fatal(err)
	}
	cred, err := relyingParty(t).VerifyRegistration(challenge, webauthn.Registration{
		ClientDataJSON: unb64(t, reg.Response.ClientDataJSON), AttestationObject: unb64(t, reg.Response.AttestationObject),
	})
	return p, cred, err
}

// assert signs the challenge with the passkey and verifies the assertion against the stored credential.
func assert(t *testing.T, a *webauthntest.Authenticator, p *webauthntest.Passkey, cred webauthn.Credential, challenge []byte) (webauthn.Asserted, error) {
	t.Helper()
	as, err := a.Assert(base64.RawURLEncoding.EncodeToString(challenge), p)
	if err != nil {
		t.Fatal(err)
	}
	return relyingParty(t).VerifyAssertion(challenge, webauthn.Assertion{
		ClientDataJSON: unb64(t, as.Response.ClientDataJSON), AuthenticatorData: unb64(t, as.Response.AuthenticatorData),
		Signature: unb64(t, as.Response.Signature),
	}, webauthn.Stored{PublicKeyCOSE: cred.PublicKeyCOSE, SignCount: cred.SignCount, BackupEligible: cred.BackupEligible})
}

// What the authenticator makes is what a browser sends: its registrations and assertions verify, with the length of credential
// id, the counter and the flags it is told to use.
func TestTheAuthenticatorsAnswersVerify(t *testing.T) {
	a := webauthntest.New(origin, "launchway.test")
	a.Counter, a.BackupEligible, a.IDBytes = true, true, 20
	p, cred, err := register(t, a, []byte("challenge-of-the-registration-32"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cred.ID) != 20 || string(cred.ID) != string(p.ID) || cred.Alg != webauthn.AlgES256 || !cred.BackupEligible {
		t.Fatalf("the credential: %d bytes, alg %d, backup eligible %v", len(cred.ID), cred.Alg, cred.BackupEligible)
	}
	got, err := assert(t, a, p, cred, []byte("challenge-of-the-sign-in-32-byte"))
	if err != nil || got.SignCount != 1 {
		t.Fatalf("the assertion: count %d, %v", got.SignCount, err)
	}
	p.SetCount(0)
	if _, err = assert(t, a, p, webauthn.Credential{PublicKeyCOSE: cred.PublicKeyCOSE, SignCount: 5, BackupEligible: true}, []byte("c")); !errors.Is(err, webauthn.ErrCounter) {
		t.Errorf("a counter set back: %v", err)
	}
	if _, err = a.Assert("c", nil); err == nil {
		t.Error("an assertion with no passkey was made")
	}
}

// The flags the authenticator is told to leave out are left out, and an id length out of range falls back to 32 bytes.
func TestTheAuthenticatorLeavesOutTheFlagsItIsToldTo(t *testing.T) {
	a := webauthntest.New(origin, "launchway.test")
	a.UserVerified = false
	if _, _, err := register(t, a, []byte("c")); !errors.Is(err, webauthn.ErrUserVerification) {
		t.Errorf("without user verification: %v", err)
	}
	a = webauthntest.New(origin, "launchway.test")
	a.Present = false
	if _, _, err := register(t, a, []byte("c")); !errors.Is(err, webauthn.ErrUserPresence) {
		t.Errorf("without user presence: %v", err)
	}
	a = webauthntest.New(origin, "launchway.test")
	a.IDBytes = 2000
	p, cred, err := register(t, a, []byte("c"))
	if err != nil || len(cred.ID) != 32 {
		t.Fatalf("an id length out of range: %d bytes, %v", len(cred.ID), err)
	}
	re := a.Reregister("Yw", p)
	if _, err = relyingParty(t).VerifyRegistration([]byte("c"), webauthn.Registration{
		ClientDataJSON: unb64(t, re.Response.ClientDataJSON), AttestationObject: unb64(t, re.Response.AttestationObject),
	}); err != nil {
		t.Errorf("a registration made again: %v", err)
	}
}
