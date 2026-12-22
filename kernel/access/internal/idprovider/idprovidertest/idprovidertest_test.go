package idprovidertest

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

const (
	returnTo = "https://launchway.example.com/sign-in/return"
	verifier = "a-verifier-of-the-length-that-pkce-asks-for-1"
)

func testNow() time.Time { return time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC) }

func newProvider(t *testing.T) *Provider {
	t.Helper()
	p, err := New(testNow)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// serve gives the provider a request, as its server would.
func (p *Provider) serve(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	p.srv.Config.Handler.ServeHTTP(w, r)
	return w
}

func getting(path string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
}

func (p *Provider) get(path string) *httptest.ResponseRecorder { return p.serve(getting(path)) }

// asking is a request to sign in that a provider accepts, with the changes given; an empty value leaves the parameter out.
func asking(changes map[string]string) string {
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{
		"client_id": {ClientID}, "response_type": {"code"}, "scope": {"openid"}, "redirect_uri": {returnTo}, "state": {"s"}, "nonce": {"n"},
		"code_challenge_method": {"S256"}, "code_challenge": {base64.RawURLEncoding.EncodeToString(sum[:])},
	}
	for k, v := range changes {
		q.Set(k, v)
		if v == "" {
			q.Del(k)
		}
	}
	return "/authorize?" + q.Encode()
}

func (p *Provider) code(t *testing.T) string {
	t.Helper()
	back, ok := p.Visit(asking(nil))
	if !ok || back.Code == "" || back.Address != returnTo || back.State != "s" {
		t.Fatalf("came back with %+v, %v", back, ok)
	}
	return back.Code
}

// trade is the request that trades a code, with the changes given to its form.
func trade(code, id, secret string, changes map[string]string) *http.Request {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {returnTo}, "code_verifier": {verifier}}
	for k, v := range changes {
		form.Set(k, v)
	}
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/token", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if id != "" {
		r.SetBasicAuth(id, secret)
	}
	return r
}

func decode[T any](t *testing.T, r io.Reader) T {
	t.Helper()
	var out T
	if err := json.NewDecoder(r).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// idToken signs in and returns the ID token as the provider gave it, or "" when it gave none.
func (p *Provider) idToken(t *testing.T) string {
	t.Helper()
	w := p.serve(trade(p.code(t), ClientID, ClientSecret, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("the trade: %d %s", w.Code, w.Body)
	}
	return decode[struct {
		IDToken string `json:"id_token"`
	}](t, w.Body).IDToken
}

// verified checks the token against the keys the provider serves and returns its claims; ok is false when the signature does not hold.
func (p *Provider) verified(t *testing.T, token string, alg jose.SignatureAlgorithm) (claims map[string]any, ok bool) {
	t.Helper()
	signed, err := jose.ParseSignedCompact(token, []jose.SignatureAlgorithm{alg})
	if err != nil {
		return nil, false
	}
	payload, err := signed.Verify(decode[jose.JSONWebKeySet](t, p.get("/keys").Body))
	if err != nil {
		return nil, false
	}
	return decode[map[string]any](t, strings.NewReader(string(payload))), true
}

// An authorization server refuses, without sending the browser anywhere, a request of a client it does not know, for another flow,
// without openid, or without what protects the code and the token.
func TestTheProviderRefusesARequestARealOneRefuses(t *testing.T) {
	p := newProvider(t)
	for name, change := range map[string]map[string]string{
		"another client":              {"client_id": "another"},
		"the implicit flow":           {"response_type": "id_token"},
		"no openid":                   {"scope": "profile"},
		"no redirect address":         {"redirect_uri": ""},
		"a redirect address on http":  {"redirect_uri": "http://launchway.example.com/sign-in/return"},
		"a plain challenge":           {"code_challenge_method": "plain"},
		"no challenge":                {"code_challenge": ""},
		"no state":                    {"state": ""},
		"no nonce":                    {"nonce": ""},
		"a redirect address of words": {"redirect_uri": "://"},
	} {
		if back, ok := p.Visit(asking(change)); ok {
			t.Errorf("%s: sent back with %+v", name, back)
		}
	}
	if _, ok := p.Visit("://"); ok {
		t.Error("visited what is no address")
	}
	if n := p.Requests("authorize"); n != 10 {
		t.Errorf("counted %d requests, want 10", n)
	}
}

// A token endpoint trades a code once, for the client it knows, at the redirect address the code was asked with and for its verifier.
func TestTheProviderTradesACodeOnceAndOnlyForWhoAskedForIt(t *testing.T) {
	p := newProvider(t)
	refused := func(name, why string, r *http.Request) {
		t.Helper()
		w := p.serve(r)
		if got := decode[map[string]string](t, w.Body)["error"]; w.Code != http.StatusBadRequest || got != why {
			t.Errorf("%s: %d %q, want %q", name, w.Code, got, why)
		}
	}
	refused("no client", "invalid_client", trade(p.code(t), "", "", nil))
	refused("another client", "invalid_client", trade(p.code(t), "another", ClientSecret, nil))
	refused("a wrong secret", "invalid_client", trade(p.code(t), ClientID, "wrong", nil))
	refused("a code it never gave", "invalid_grant", trade("made-up", ClientID, ClientSecret, nil))
	refused("another redirect address", "invalid_grant", trade(p.code(t), ClientID, ClientSecret, map[string]string{"redirect_uri": returnTo + "/x"}))
	code := p.code(t)
	refused("another verifier", "invalid_grant", trade(code, ClientID, ClientSecret, map[string]string{"code_verifier": "another"}))
	refused("the code of a trade that failed", "invalid_grant", trade(code, ClientID, ClientSecret, nil))
	refused("a form that is too large", "invalid_request", trade(strings.Repeat("c", 1<<17), ClientID, ClientSecret, nil))
	code = p.code(t)
	if w := p.serve(trade(code, ClientID, ClientSecret, nil)); w.Code != http.StatusOK {
		t.Fatalf("a good trade: %d %s", w.Code, w.Body)
	}
	refused("a code used already", "invalid_grant", trade(code, ClientID, ClientSecret, nil))
}

// The token names who signed in, for this client and this request, and its signature holds with the keys the provider serves.
func TestTheProviderSignsWhoSignedIn(t *testing.T) {
	p := newProvider(t)
	p.SignInAs("sub-sam")
	claims, ok := p.verified(t, p.idToken(t), jose.RS256)
	now := float64(testNow().Unix())
	if !ok || claims["sub"] != "sub-sam" || claims["aud"] != ClientID || claims["nonce"] != "n" || claims["iss"] != p.Issuer || claims["auth_time"] != now || claims["iat"] != now {
		t.Errorf("claims %v, %v", claims, ok)
	}
	if got := p.LastAsk().Get("nonce"); got != "n" {
		t.Errorf("the last request had the nonce %q", got)
	}
	p.SignWithECDSA()
	if _, ok = p.verified(t, p.idToken(t), jose.ES256); !ok {
		t.Error("a token signed with ES256 does not verify")
	}
	if len(p.Roots()) == 0 {
		t.Error("no certificate to trust")
	}
}

// Each fault of the claims changes the one claim it names, in a token whose signature still holds: the client must read the claims.
func TestAFaultOfTheClaimsIsWellSigned(t *testing.T) {
	p := newProvider(t)
	good, _ := p.verified(t, p.idToken(t), jose.RS256)
	for fault, claim := range map[Fault]string{
		WrongNonce: "nonce", NoNonce: "nonce", WrongAudience: "aud", TwoAudiences: "aud", WrongAuthorizedParty: "azp", WrongIssuer: "iss", NoSubject: "sub",
		LongSubject: "sub", Expired: "exp", JustExpired: "exp", NoIssueTime: "iat", OldIssueTime: "iat", FutureIssueTime: "iat", NoAuthTime: "auth_time",
		OldAuthTime: "auth_time", FutureAuthTime: "auth_time",
	} {
		p.Break(fault)
		bad, ok := p.verified(t, p.idToken(t), jose.RS256)
		if !ok {
			t.Errorf("%s: the signature does not hold", fault)
			continue
		}
		text := func(v any) string { return string(mustJSON(t, v)) }
		if text(bad[claim]) == text(good[claim]) {
			t.Errorf("%s: %s is %v as in a good token", fault, claim, bad[claim])
		}
		for k, v := range good {
			if k != claim && text(bad[k]) != text(v) {
				t.Errorf("%s: %s changed too, to %v", fault, k, bad[k])
			}
		}
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Each fault of the signature gives a token no client may take: unsigned, signed with the shared secret, or by a key not served.
func TestAFaultOfTheSignatureDoesNotVerify(t *testing.T) {
	p := newProvider(t)
	for _, fault := range []Fault{NotSigned, SignedWithTheSecret, SignedWithAnotherKey} {
		p.Break(fault)
		if _, ok := p.verified(t, p.idToken(t), jose.RS256); ok {
			t.Errorf("%s: the token verifies", fault)
		}
	}
	p.Break(WeakKey)
	key, ok := decode[jose.JSONWebKeySet](t, p.get("/keys").Body).Keys[0].Key.(*rsa.PublicKey)
	if !ok || key.N.BitLen() >= 2048 {
		t.Errorf("the weak key is %v", key)
	}
	p.Break(NoIDToken)
	if token := p.idToken(t); token != "" {
		t.Errorf("a token where there is to be none: %q", token)
	}
}

// Each fault of the answer to the browser is what it says.
func TestAFaultOfTheReturn(t *testing.T) {
	p := newProvider(t)
	for fault, want := range map[Fault]func(Return) bool{
		None:              func(r Return) bool { return r.Issuer == p.Issuer && r.Error == "" && r.Code != "" },
		Deny:              func(r Return) bool { return r.Error == "access_denied" && r.Code == "" },
		WrongAnswerIssuer: func(r Return) bool { return r.Issuer != "" && r.Issuer != p.Issuer },
		NoAnswerIssuer:    func(r Return) bool { return r.Issuer == "" && r.Code != "" },
	} {
		p.Break(fault)
		if back, ok := p.Visit(asking(nil)); !ok || !want(back) {
			t.Errorf("%q: came back with %+v, %v", fault, back, ok)
		}
	}
}

// Each fault of the documents is what it says, and a redirect leads to the address the test counts.
func TestAFaultOfTheDocuments(t *testing.T) {
	const discovery, limit = "/o/app/.well-known/openid-configuration", 1 << 20
	p := newProvider(t)
	doc := func(fault Fault) map[string]any {
		p.Break(fault)
		return decode[map[string]any](t, p.get(discovery).Body)
	}
	good := doc(None)
	for fault, member := range map[Fault]string{
		WrongDiscoveryIssuer: "issuer", PlainTokenEndpoint: "token_endpoint", InsideTokenEndpoint: "token_endpoint",
		OnlySharedKeys: "id_token_signing_alg_values_supported", PlainChallengeAllowed: "code_challenge_methods_supported",
	} {
		if bad := doc(fault); string(mustJSON(t, bad[member])) == string(mustJSON(t, good[member])) {
			t.Errorf("%s: %s is %v as in a good document", fault, member, bad[member])
		}
	}
	p.Break(Down)
	if w := p.get(discovery); w.Code != http.StatusBadGateway {
		t.Errorf("down: %d", w.Code)
	}
	p.Break(NoKeys)
	if set := decode[jose.JSONWebKeySet](t, p.get("/keys").Body); len(set.Keys) != 0 {
		t.Errorf("no keys: %d", len(set.Keys))
	}
	for fault, r := range map[Fault]*http.Request{
		HugeDiscovery: getting(discovery), HugeKeys: getting("/keys"),
		HugeToken: trade(p.code(t), ClientID, ClientSecret, nil),
	} {
		p.Break(fault)
		if w := p.serve(r); w.Code != http.StatusOK || w.Body.Len() <= limit {
			t.Errorf("%s: %d with %d bytes", fault, w.Code, w.Body.Len())
		}
	}
	for fault, r := range map[Fault]*http.Request{
		RedirectedDiscovery: getting(discovery), RedirectedKeys: getting("/keys"),
		RedirectedToken: trade("any", ClientID, ClientSecret, nil),
	} {
		p.Break(fault)
		if to := p.serve(r).Header().Get("Location"); !strings.HasSuffix(to, "/inside") {
			t.Errorf("%s: sent to %q", fault, to)
		}
	}
	if p.Inside() != 0 {
		t.Error("counted a request nobody made")
	}
	p.get("/inside")
	if p.Inside() != 1 {
		t.Error("did not count the request inside")
	}
}

// A slow token endpoint answers nothing until the client gives up.
func TestASlowTokenEndpointWaitsForTheClientToGiveUp(t *testing.T) {
	p := newProvider(t)
	p.Break(SlowToken)
	ctx, cancel := context.WithCancel(t.Context())
	asked := trade("any", ClientID, ClientSecret, nil).WithContext(ctx)
	answered := make(chan int, 1)
	go func() { answered <- p.serve(asked).Body.Len() }()
	for p.Requests("token") == 0 {
		select {
		case <-answered:
			t.Fatal("answered before the client gave up")
		default:
		}
	}
	cancel()
	if n := <-answered; n != 0 {
		t.Errorf("answered %d bytes", n)
	}
}
