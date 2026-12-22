package idprovider

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

const returnAddress = "https://launchway.example.com/sign-in/return/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91"

type rig struct {
	t     *testing.T
	p     *idprovidertest.Provider
	c     *Client
	party Party
}

// testTime is what the clock of the client and of the test provider says.
func testTime() time.Time { return time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC) }

func inside() map[string][]netip.Prefix {
	return map[string][]netip.Prefix{"127.0.0.1": {netip.MustParsePrefix("127.0.0.1/32")}}
}

func newRig(t *testing.T, private map[string][]netip.Prefix) *rig {
	t.Helper()
	clk := clock.NewFake(testTime())
	p, err := idprovidertest.New(clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	c, err := New(Config{Clock: clk, Private: private, Options: []httpclient.Option{httpclient.WithExtraRoots(p.Roots())}})
	if err != nil {
		t.Fatal(err)
	}
	return &rig{t: t, p: p, c: c, party: Party{Issuer: p.Issuer, ClientID: idprovidertest.ClientID, Secret: idprovidertest.ClientSecret, Return: returnAddress}}
}

func ask() Ask {
	return Ask{State: "state", Nonce: "nonce", Verifier: strings.Repeat("v", 43)}
}

// visit starts a sign-in and does what the browser does.
func (r *rig) visit(a Ask) idprovidertest.Return {
	r.t.Helper()
	address, err := r.c.Address(r.t.Context(), r.party, a)
	if err != nil {
		r.t.Fatal(err)
	}
	back, ok := r.p.Visit(address)
	if !ok {
		r.t.Fatal("the provider refused the request")
	}
	return back
}

func (r *rig) signIn(a Ask) (Proof, error) {
	r.t.Helper()
	back := r.visit(a)
	return r.c.Exchange(r.t.Context(), r.party, Answer{Code: back.Code, Issuer: back.Issuer, Nonce: a.Nonce, Verifier: a.Verifier})
}

func reasonOf(err error) string {
	var p *Problem
	if errors.As(err, &p) {
		return p.Reason
	}
	return ""
}

func TestASignInProvesTheSubjectAndWhen(t *testing.T) {
	r := newRig(t, inside())
	for _, useEC := range []bool{false, true} {
		if useEC {
			r.p.SignWithECDSA()
		}
		got, err := r.signIn(ask())
		if err != nil || got.Subject != "sub-alex" || got.At == nil || !got.At.Equal(testTime()) {
			t.Fatalf("ECDSA %v: %+v %v", useEC, got, err)
		}
	}
	asked := r.p.LastAsk()
	if asked.Get("redirect_uri") != returnAddress || asked.Get("code_challenge_method") != "S256" || asked.Get("scope") != "openid" || asked.Has("max_age") {
		t.Errorf("asked %v", asked)
	}
	if strings.Contains(asked.Encode(), strings.Repeat("v", 43)) {
		t.Error("the PKCE verifier went to the browser")
	}
	fresh := ask()
	fresh.Fresh = true
	if _, err := r.signIn(fresh); err != nil {
		t.Fatal(err)
	}
	if asked = r.p.LastAsk(); asked.Get("max_age") != "0" || asked.Get("prompt") != "login" {
		t.Errorf("a fresh sign-in asked %v", asked)
	}
}

func TestATokenThatProvesNothingIsRefused(t *testing.T) {
	r := newRig(t, inside())
	for _, f := range []idprovidertest.Fault{
		idprovidertest.WrongNonce, idprovidertest.NoNonce, idprovidertest.WrongAudience, idprovidertest.TwoAudiences, idprovidertest.WrongAuthorizedParty,
		idprovidertest.WrongIssuer, idprovidertest.Expired, idprovidertest.NotSigned, idprovidertest.SignedWithTheSecret, idprovidertest.SignedWithAnotherKey,
		idprovidertest.NoSubject, idprovidertest.LongSubject, idprovidertest.FutureAuthTime, idprovidertest.NoIDToken,
		idprovidertest.WrongAnswerIssuer, idprovidertest.NoAnswerIssuer,
	} {
		t.Run(string(f), func(t *testing.T) {
			r.p.Break(f)
			defer r.p.Break(idprovidertest.None)
			if got, err := r.signIn(ask()); !errors.Is(err, ErrRefused) || got.Subject != "" {
				t.Errorf("%+v %v", got, err)
			}
		})
	}
}

func TestAProvidersClockMayBeALittleOff(t *testing.T) {
	r := newRig(t, inside())
	r.p.Break(idprovidertest.JustExpired)
	if _, err := r.signIn(ask()); err != nil {
		t.Errorf("a token that expired 30 seconds ago: %v", err)
	}
}

func TestATokenWithoutTheTimeOfTheSignInSaysSo(t *testing.T) {
	r := newRig(t, inside())
	r.p.Break(idprovidertest.NoAuthTime)
	if got, err := r.signIn(ask()); err != nil || got.At != nil {
		t.Errorf("%+v %v", got, err)
	}
}

func TestACodeIsTradedOnlyWithItsVerifierItsAddressAndOnce(t *testing.T) {
	r := newRig(t, inside())
	a := ask()
	trade := func(party Party, back idprovidertest.Return, verifier string) error {
		_, err := r.c.Exchange(t.Context(), party, Answer{Code: back.Code, Issuer: back.Issuer, Nonce: a.Nonce, Verifier: verifier})
		return err
	}
	if err := trade(r.party, r.visit(a), strings.Repeat("w", 43)); !errors.Is(err, ErrRefused) {
		t.Errorf("another verifier: %v", err)
	}
	elsewhere := r.party
	elsewhere.Return += "x"
	if err := trade(elsewhere, r.visit(a), a.Verifier); !errors.Is(err, ErrRefused) {
		t.Errorf("another return address: %v", err)
	}
	back := r.visit(a)
	if err := trade(r.party, back, a.Verifier); err != nil {
		t.Fatal(err)
	}
	if err := trade(r.party, back, a.Verifier); !errors.Is(err, ErrRefused) {
		t.Errorf("the same code again: %v", err)
	}
}

func TestADocumentThatCannotBeUsedIsNamed(t *testing.T) {
	r := newRig(t, inside())
	for f, want := range map[idprovidertest.Fault]string{
		idprovidertest.WrongDiscoveryIssuer: ReasonIssuer, idprovidertest.PlainTokenEndpoint: ReasonAnswer, idprovidertest.OnlySharedKeys: ReasonAlgorithm,
		idprovidertest.HugeDiscovery: ReasonAnswer, idprovidertest.HugeKeys: ReasonAnswer, idprovidertest.NoKeys: ReasonKeys, idprovidertest.WeakKey: ReasonKeys,
		idprovidertest.RedirectedDiscovery: ReasonAnswer, idprovidertest.RedirectedKeys: ReasonAnswer, idprovidertest.Down: ReasonUnreachable,
		idprovidertest.PlainChallengeAllowed: ReasonChallenge,
	} {
		r.p.Break(f)
		if got := reasonOf(r.c.Check(t.Context(), r.party.Issuer)); got != want {
			t.Errorf("%s: %q, want %q", f, got, want)
		}
	}
	if n := r.p.Inside(); n != 0 {
		t.Errorf("a redirect was followed %d times", n)
	}
	r.p.Break(idprovidertest.None)
	if err := r.c.Check(t.Context(), r.party.Issuer); err != nil {
		t.Errorf("the provider repaired: %v", err)
	}
}

func TestATokenAnswerIsBoundedAndNeverRedirected(t *testing.T) {
	r := newRig(t, inside())
	for f, want := range map[idprovidertest.Fault]string{idprovidertest.HugeToken: ReasonUnreachable, idprovidertest.RedirectedToken: ReasonAnswer} {
		r.p.Break(f)
		_, err := r.signIn(ask())
		if got := reasonOf(err); got != want {
			t.Errorf("%s: %q %v, want %q", f, got, err, want)
		}
	}
	if n := r.p.Inside(); n != 0 {
		t.Errorf("a redirect was followed %d times", n)
	}
}

func TestASlowProviderIsGivenUpOn(t *testing.T) {
	r := newRig(t, inside())
	a := ask()
	back := r.visit(a)
	r.p.Break(idprovidertest.SlowToken)
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	_, err := r.c.Exchange(ctx, r.party, Answer{Code: back.Code, Issuer: back.Issuer, Nonce: a.Nonce, Verifier: a.Verifier})
	if reasonOf(err) != ReasonUnreachable {
		t.Errorf("%v", err)
	}
}

func TestAnInsideAddressNeedsTheOperator(t *testing.T) {
	r := newRig(t, nil)
	if got := reasonOf(r.c.Check(t.Context(), r.party.Issuer)); got != ReasonInside {
		t.Errorf("a provider on this machine: %q", got)
	}
	if n := r.p.Requests("discovery"); n != 0 {
		t.Errorf("%d requests reached it", n)
	}
	// A host the operator allowed gives no other host the way in, even one with the same address.
	r = newRig(t, inside())
	r.p.Break(idprovidertest.InsideTokenEndpoint)
	if _, err := r.signIn(ask()); reasonOf(err) != ReasonInside || r.p.Inside() != 0 {
		t.Errorf("a token endpoint on another inside host: %v, %d requests", err, r.p.Inside())
	}
}

func TestOnlyAPlainHTTPSAddressIsAnIssuer(t *testing.T) {
	for _, bad := range []string{
		"", "http://id.example.com", "https://", "id.example.com", "https://user:pass@id.example.com", "https://id.example.com?x=1", "https://id.example.com?",
		"https://id.example.com#x", "https://id.example.com#", "javascript:alert(1)", "https://id.example.com/" + strings.Repeat("a", MaxIssuer),
	} {
		if err := CheckIssuer(bad); reasonOf(err) != ReasonAddress {
			t.Errorf("%q: %v", bad, err)
		}
	}
	if err := CheckIssuer("https://id.example.com/application/o/launchway/"); err != nil {
		t.Error(err)
	}
}

func TestADocumentIsKeptAndKeysAreReadEachTime(t *testing.T) {
	r := newRig(t, inside())
	for range 3 {
		if _, err := r.signIn(ask()); err != nil {
			t.Fatal(err)
		}
	}
	if d, k := r.p.Requests("discovery"), r.p.Requests("keys"); d != 1 || k != 3 {
		t.Errorf("%d documents and %d key sets read", d, k)
	}
}

func TestOneProviderCannotTakeEveryPlace(t *testing.T) {
	r := newRig(t, inside())
	for range placesEach {
		if !r.c.enter(r.party.Issuer) {
			t.Fatal("no place")
		}
	}
	if got := reasonOf(r.c.Check(t.Context(), r.party.Issuer)); got != ReasonBusy {
		t.Errorf("one more: %q", got)
	}
	if !r.c.enter("https://another.example.com") {
		t.Error("another provider has no place")
	}
	r.c.leave(r.party.Issuer)
	if err := r.c.Check(t.Context(), r.party.Issuer); err != nil {
		t.Error(err)
	}
}

func TestNoErrorCarriesWhatTheProviderSaid(t *testing.T) {
	r := newRig(t, inside())
	a := ask()
	back := r.visit(a)
	wrong := r.party
	wrong.Secret = "wrong"
	_, err := r.c.Exchange(t.Context(), wrong, Answer{Code: back.Code, Issuer: back.Issuer, Nonce: a.Nonce, Verifier: a.Verifier})
	var log bytes.Buffer
	slog.New(slog.NewTextHandler(&log, nil)).Error("refused", "error", err)
	if !errors.Is(err, ErrRefused) || strings.Contains(log.String(), back.Code) || strings.Contains(log.String(), idprovidertest.ClientSecret) {
		t.Errorf("%s", log.String())
	}
	if u, perr := url.Parse(r.party.Issuer); perr != nil || u.Scheme != "https" {
		t.Error("the test provider is not on https")
	}
}
