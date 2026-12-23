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

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

const returnAddress = "https://launchway.example.com/sign-in/return/0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91"

type rig struct {
	t     *testing.T
	p     *idprovidertest.Provider
	c     *Client
	clk   *clock.Fake
	log   bytes.Buffer
	party Party
}

// testTime is what the clock of the client and of the test provider says.
func testTime() time.Time { return time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC) }

// inside allows the test provider, which is on this machine, to the Organizations named, or to every one.
func inside(orgs ...uuid.UUID) func(p *idprovidertest.Provider) []Host {
	return func(p *idprovidertest.Provider) []Host {
		return []Host{{Address: hostOf(p.Issuer), Networks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Organizations: orgs}}
	}
}

func nowhere(*idprovidertest.Provider) []Host { return nil }

func newRig(t *testing.T, private func(*idprovidertest.Provider) []Host) *rig {
	t.Helper()
	clk := clock.NewFake(testTime())
	p, err := idprovidertest.New(clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	r := &rig{t: t, p: p, clk: clk}
	r.c, err = New(Config{Clock: clk, Private: private(p), Log: slog.New(slog.NewTextHandler(&r.log, nil)), Options: []httpclient.Option{httpclient.WithExtraRoots(p.Roots())}})
	if err != nil {
		t.Fatal(err)
	}
	r.party = Party{Organization: uuid.New(), Connection: uuid.New(), Issuer: p.Issuer, ClientID: idprovidertest.ClientID, Secret: idprovidertest.ClientSecret, Return: returnAddress}
	return r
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
		idprovidertest.NoIssueTime, idprovidertest.OldIssueTime, idprovidertest.FutureIssueTime,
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
		if got := reasonOf(r.c.Check(t.Context(), r.party)); got != want {
			t.Errorf("%s: %q, want %q", f, got, want)
		}
	}
	if n := r.p.Inside(); n != 0 {
		t.Errorf("a redirect was followed %d times", n)
	}
	r.p.Break(idprovidertest.None)
	if err := r.c.Check(t.Context(), r.party); err != nil {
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
	r := newRig(t, nowhere)
	err := r.c.Check(t.Context(), r.party)
	if reasonOf(err) != ReasonInside {
		t.Errorf("a provider on this machine: %v", err)
	}
	if n := r.p.Requests("discovery"); n != 0 {
		t.Errorf("%d requests reached it", n)
	}
	// The answer is that of a provider that is down, and the operator's log tells them apart.
	var inner, down *Problem
	if !errors.As(err, &inner) || !errors.As(errUnreachable(), &down) || inner.Text != down.Text {
		t.Errorf("an inside address: %v, a provider that is down: %v", inner, down)
	}
	if !strings.Contains(r.log.String(), "reason="+ReasonInside) || !strings.Contains(r.log.String(), r.party.Connection.String()) {
		t.Errorf("the log says %s", r.log.String())
	}
	// A host the operator allowed gives no other host the way in, even one with the same address.
	r = newRig(t, inside())
	r.p.Break(idprovidertest.InsideTokenEndpoint)
	if _, err := r.signIn(ask()); reasonOf(err) != ReasonInside || r.p.Inside() != 0 {
		t.Errorf("a token endpoint on another inside host: %v, %d requests", err, r.p.Inside())
	}
}

// The operator allows a host and port to the Organizations it names: to no other Organization, and at no other port.
func TestAnInsideProviderIsForItsPortAndItsOrganizations(t *testing.T) {
	mine := uuid.New()
	r := newRig(t, inside(mine))
	if got := reasonOf(r.c.Check(t.Context(), r.party)); got != ReasonInside {
		t.Errorf("an Organization that is not named: %q", got)
	}
	theirs := r.party
	r.party.Organization = mine
	if _, err := r.signIn(ask()); err != nil {
		t.Fatalf("the Organization that is named: %v", err)
	}
	// What was read for the one that may is not served to the one that may not.
	if _, err := r.c.Address(t.Context(), theirs, ask()); reasonOf(err) != ReasonInside {
		t.Errorf("a document read for another Organization: %v", err)
	}
	r = newRig(t, func(p *idprovidertest.Provider) []Host {
		h := inside()(p)
		h[0].Address = "127.0.0.1:443"
		return h
	})
	if got := reasonOf(r.c.Check(t.Context(), r.party)); got != ReasonInside {
		t.Errorf("another port: %q", got)
	}
}

// A provider on a public address cannot send this server to a host inside, not even to one the operator allowed as a provider.
func TestAPublicProviderPointsNowhereInside(t *testing.T) {
	r := newRig(t, inside())
	document, err := r.c.document(t.Context(), r.c.reach(r.party))
	if err != nil {
		t.Fatal(err)
	}
	public := r.party
	public.Issuer = "https://id.example.com/"
	document.Issuer = public.Issuer
	r.c.kept[source{issuer: public.Issuer}] = kept{doc: document, at: testTime()}
	if _, err = r.c.Exchange(t.Context(), public, Answer{Code: "code", Issuer: public.Issuer, Nonce: "nonce", Verifier: "verifier"}); reasonOf(err) != ReasonInside {
		t.Errorf("the token endpoint: %v", err)
	}
	if _, err = r.c.keys(t.Context(), r.c.reach(public), document); reasonOf(err) != ReasonInside {
		t.Errorf("the keys: %v", err)
	}
	if n := r.p.Requests("token") + r.p.Requests("keys"); n != 0 {
		t.Errorf("%d requests reached the inside host", n)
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

// A provider that is down is asked again after a few seconds and not by every sign-in, and a browser that goes away does not make it so.
func TestAFailureIsRememberedForSeconds(t *testing.T) {
	r := newRig(t, inside())
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := r.c.Address(gone, r.party, ask()); err == nil {
		t.Error("a request nobody waits for was answered")
	}
	r.visit(ask())
	r.clk.Advance(discoveryLife)
	r.p.Break(idprovidertest.Down)
	before := r.p.Requests("discovery")
	for range 3 {
		if _, err := r.c.Address(t.Context(), r.party, ask()); reasonOf(err) != ReasonUnreachable {
			t.Errorf("a provider that is down: %v", err)
		}
	}
	if n := r.p.Requests("discovery") - before; n != 1 {
		t.Errorf("asked %d times", n)
	}
	r.p.Break(idprovidertest.None)
	r.clk.Advance(failureLife)
	r.visit(ask())
}

// fill takes places for the party until there is none, and says how many it got.
func (r *rig) fill(p Party) int {
	n := 0
	for {
		if entered, _ := r.c.enter(p); !entered {
			break
		}
		n++
	}
	return n
}

// Places are an Organization's, whatever issuers it types: one with eight issuers on one host, or with another's issuer, fills its own.
func TestAnOrganizationFillsOnlyItsOwnPlaces(t *testing.T) {
	r := newRig(t, inside())
	if n := r.fill(r.party); n != placesConnection {
		t.Errorf("one connection has %d places", n)
	}
	if got := reasonOf(r.c.Check(t.Context(), r.party)); got != ReasonBusy {
		t.Errorf("one more: %q", got)
	}
	many := Party{Organization: uuid.New()}
	taken := 0
	for i := range 8 {
		many.Connection, many.Issuer = uuid.New(), "https://id.example.com/"+string(rune('a'+i))
		taken += r.fill(many)
	}
	if taken != placesOrganization {
		t.Errorf("eight issuers on one host have %d places", taken)
	}
	victim := r.party
	victim.Organization, victim.Connection = uuid.New(), uuid.New()
	if err := r.c.Check(t.Context(), victim); err != nil {
		t.Errorf("another Organization with the issuer of the first: %v", err)
	}
	r.c.leave(r.party)
	if err := r.c.Check(t.Context(), r.party); err != nil {
		t.Errorf("a place that was left: %v", err)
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

// One client address holds two of a connection's places, so the others are left for everyone else.
func TestOneAddressHoldsTwoOfAConnectionsPlaces(t *testing.T) {
	r := newRig(t, inside())
	mine := r.party
	mine.From = "192.0.2.1"
	if n := r.fill(mine); n != 2 {
		t.Errorf("one address has %d places", n)
	}
	theirs := r.party
	theirs.From = "192.0.2.2"
	if err := r.c.Check(t.Context(), theirs); err != nil {
		t.Errorf("another address: %v", err)
	}
	elsewhere := mine
	elsewhere.Connection = uuid.New()
	if n := r.fill(elsewhere); n != 2 {
		t.Errorf("the address at another connection has %d places", n)
	}
}

// Few steps wait for a place, because each holds its request meanwhile: one for one connection and two on the server.
func TestFewStepsWaitForAPlace(t *testing.T) {
	r := newRig(t, inside())
	first, second, third := uuid.New(), uuid.New(), uuid.New()
	if !r.c.queue(first) || r.c.queue(first) {
		t.Error("one step of a connection waits, and no second")
	}
	if !r.c.queue(second) || r.c.queue(third) {
		t.Error("two steps wait on a server, and no third")
	}
	r.c.unqueue(first)
	if !r.c.queue(third) {
		t.Error("the room of one that stopped waiting is free")
	}
}

// Where the browser goes is made from the discovery document. Only fetching it asks the provider, so only that takes a place.
func TestASignInStartsWithoutAPlaceOnceTheProviderIsKnown(t *testing.T) {
	r := newRig(t, inside())
	if _, err := r.c.Address(t.Context(), r.party, ask()); err != nil {
		t.Fatal(err)
	}
	r.fill(r.party)
	before := r.p.Requests("discovery")
	address, err := r.c.Address(t.Context(), r.party, ask())
	if err != nil || address == "" || r.p.Requests("discovery") != before {
		t.Errorf("a start of a known provider with no place free: %q %v", address, err)
	}
	r.clk.Advance(discoveryLife)
	if _, err = r.c.Address(t.Context(), r.party, ask()); reasonOf(err) != ReasonBusy {
		t.Errorf("a start that has to fetch: %v", err)
	}
}

// A step waits for a place that is given back, and gives up when none is.
func TestAStepWaitsForAPlace(t *testing.T) {
	r := newRig(t, inside())
	held, err := r.c.Hold(t.Context(), r.party)
	if err != nil {
		t.Fatal(err)
	}
	if n := r.fill(r.party); n != placesConnection-1 {
		t.Errorf("%d more places", n)
	}
	got := make(chan error, 1)
	go func() { got <- r.c.Check(t.Context(), r.party) }()
	held.Free()
	held.Free()
	if err = <-got; err != nil {
		t.Errorf("a place that was given back: %v", err)
	}
	if n := r.fill(r.party); n != 1 {
		t.Errorf("freeing twice gave back %d places", n)
	}
	gone, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = r.c.Hold(gone, r.party); reasonOf(err) != ReasonBusy {
		t.Errorf("no place for a caller who left: %v", err)
	}
}
