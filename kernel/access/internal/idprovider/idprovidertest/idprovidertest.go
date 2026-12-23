// Package idprovidertest is an OpenID Connect provider for tests. It serves discovery, keys, and the authorization and token
// endpoints over TLS, signs ID tokens with a key of its own, and signs in whoever the test chooses, without asking anything. A
// test can make it misbehave in the ways a client of a provider must catch. It checks what a real provider checks: the client, the
// exact redirect address, that a code is used once, and PKCE with S256. It is for tests only; nothing outside a test imports it.
package idprovidertest

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

// Fault makes the provider misbehave.
type Fault string

// The faults. The first group is of the ID token, the second of what the provider serves.
const (
	None                  Fault = ""
	WrongNonce            Fault = "wrong-nonce"
	NoNonce               Fault = "no-nonce"
	WrongAudience         Fault = "wrong-audience"
	TwoAudiences          Fault = "two-audiences"
	WrongAuthorizedParty  Fault = "wrong-authorized-party"
	WrongIssuer           Fault = "wrong-issuer"
	Expired               Fault = "expired"
	JustExpired           Fault = "just-expired"
	NotSigned             Fault = "not-signed"
	SignedWithTheSecret   Fault = "signed-with-the-secret"
	SignedWithAnotherKey  Fault = "signed-with-another-key"
	NoSubject             Fault = "no-subject"
	LongSubject           Fault = "long-subject"
	NoAuthTime            Fault = "no-auth-time"
	OldAuthTime           Fault = "old-auth-time"
	FutureAuthTime        Fault = "future-auth-time"
	NoIssueTime           Fault = "no-issue-time"
	OldIssueTime          Fault = "old-issue-time"
	FutureIssueTime       Fault = "future-issue-time"
	NoIDToken             Fault = "no-id-token"
	WrongAnswerIssuer     Fault = "wrong-answer-issuer"
	NoAnswerIssuer        Fault = "no-answer-issuer"
	Deny                  Fault = "deny"
	WrongDiscoveryIssuer  Fault = "wrong-discovery-issuer"
	PlainTokenEndpoint    Fault = "plain-token-endpoint"
	InsideTokenEndpoint   Fault = "inside-token-endpoint"
	OnlySharedKeys        Fault = "only-shared-keys"
	HugeDiscovery         Fault = "huge-discovery"
	HugeKeys              Fault = "huge-keys"
	HugeToken             Fault = "huge-token"
	NoKeys                Fault = "no-keys"
	WeakKey               Fault = "weak-key"
	RedirectedDiscovery   Fault = "redirected-discovery"
	RedirectedKeys        Fault = "redirected-keys"
	RedirectedToken       Fault = "redirected-token"
	SlowToken             Fault = "slow-token"
	SlowUnknownCode       Fault = "slow-unknown-code"
	Down                  Fault = "down"
	PlainChallengeAllowed Fault = "no-s256"
)

// ClientID and ClientSecret are the credentials of the one client the provider knows.
const (
	ClientID     = "launchway"
	ClientSecret = "example-client-secret"
)

// Provider is a running provider.
type Provider struct {
	// Issuer is the provider's issuer. Like a real provider's it may end in a slash.
	Issuer string
	// Inside counts the requests that reached the address the provider redirects to, or names as an endpoint, when it misbehaves.
	Inside func() int

	srv    *httptest.Server
	now    func() time.Time
	key    *rsa.PrivateKey
	ec     *ecdsa.PrivateKey
	other  *rsa.PrivateKey
	weak   *rsa.PrivateKey
	mu     sync.Mutex
	fault  Fault
	person string
	useEC  bool
	codes  map[string]grant
	seen   map[string]int
	last   url.Values
	free   chan struct{}
	held   chan struct{}
	holds  chan struct{}
}

type grant struct{ redirect, challenge, nonce, person string }

// New starts a provider whose clock is now, which signs in the subject "sub-alex".
func New(now func() time.Time) (*Provider, error) {
	p := &Provider{now: now, person: "sub-alex", codes: map[string]grant{}, seen: map[string]int{}, free: make(chan struct{}), held: make(chan struct{}), holds: make(chan struct{}, 64)}
	var err error
	for _, k := range []struct {
		to   **rsa.PrivateKey
		bits int
	}{{&p.key, 2048}, {&p.other, 2048}, {&p.weak, 1024}} {
		if *k.to, err = rsa.GenerateKey(rand.Reader, k.bits); err != nil {
			return nil, err
		}
	}
	if p.ec, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /o/app/.well-known/openid-configuration", p.discovery)
	mux.HandleFunc("GET /keys", p.keys)
	mux.HandleFunc("GET /authorize", p.authorize)
	mux.HandleFunc("POST /token", p.token)
	mux.HandleFunc("/inside", func(w http.ResponseWriter, _ *http.Request) { p.count("inside"); w.WriteHeader(http.StatusOK) })
	p.srv = httptest.NewTLSServer(mux)
	p.Issuer = p.srv.URL + "/o/app/"
	p.Inside = func() int { return p.Requests("inside") }
	return p, nil
}

// Close stops the provider.
func (p *Provider) Close() {
	close(p.free)
	p.srv.Close()
}

// Roots are the certificates a client must trust to reach the provider, as PEM.
func (p *Provider) Roots() []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.srv.Certificate().Raw})
}

// Holds carries one value for each exchange that SlowUnknownCode begins to hold.
func (p *Provider) Holds() <-chan struct{} { return p.holds }

// Release answers the exchanges that SlowUnknownCode holds, and holds no more.
func (p *Provider) Release() { close(p.held) }

// SignInAs chooses the subject of the next sign-ins.
func (p *Provider) SignInAs(subject string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.person = subject
}

// Break makes the provider misbehave until it is told None.
func (p *Provider) Break(f Fault) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.fault = f
}

// SignWithECDSA makes the provider sign with ES256 in place of RS256.
func (p *Provider) SignWithECDSA() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.useEC = true
}

// Requests is how many requests an endpoint served: discovery, keys, token or inside.
func (p *Provider) Requests(endpoint string) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.seen[endpoint]
}

// LastAsk are the parameters of the last authorization request.
func (p *Provider) LastAsk() url.Values {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.last
}

// Return is what the provider sends the browser back with.
type Return struct {
	Address, Code, State, Issuer, Error string
}

// Visit does what a browser does with the address a client sends it to: it asks the provider, which signs the person in, and
// reads where the provider sends it back to. ok is false when the provider refused the request itself.
func (p *Provider) Visit(address string) (Return, bool) {
	u, err := url.Parse(address)
	if err != nil {
		return Return{}, false
	}
	w := httptest.NewRecorder()
	p.authorize(w, &http.Request{Method: http.MethodGet, URL: u})
	back, err := url.Parse(w.Header().Get("Location"))
	if w.Code != http.StatusFound || err != nil {
		return Return{}, false
	}
	q := back.Query()
	back.RawQuery = ""
	return Return{Address: back.String(), Code: q.Get("code"), State: q.Get("state"), Issuer: q.Get("iss"), Error: q.Get("error")}, true
}

func (p *Provider) count(endpoint string) Fault {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seen[endpoint]++
	return p.fault
}

func reply(w http.ResponseWriter, code int, v any) {
	text, err := json.Marshal(v)
	if err != nil {
		code, text = http.StatusInternalServerError, nil
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	if _, err = w.Write(text); err != nil {
		return
	}
}

func refuse(w http.ResponseWriter, why string) {
	reply(w, http.StatusBadRequest, map[string]string{"error": why, "error_description": "example-client-secret and the code are never to be shown"})
}

// padding is a member that makes an answer larger than any client should read.
func padding() string { return strings.Repeat("x", 3<<20) }

func (p *Provider) discovery(w http.ResponseWriter, _ *http.Request) {
	fault := p.count("discovery")
	if fault == Down {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	if fault == RedirectedDiscovery {
		w.Header().Set("Location", p.srv.URL+"/inside")
		w.WriteHeader(http.StatusFound)
		return
	}
	doc := map[string]any{
		"issuer": p.Issuer, "authorization_endpoint": p.srv.URL + "/authorize", "token_endpoint": p.srv.URL + "/token",
		"jwks_uri": p.srv.URL + "/keys", "response_types_supported": []string{"code"}, "subject_types_supported": []string{"public"},
		"id_token_signing_alg_values_supported": []string{"RS256", "ES256", "HS256", "none"}, "code_challenge_methods_supported": []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"client_secret_post", "client_secret_basic"}, "authorization_response_iss_parameter_supported": true,
	}
	switch fault {
	case WrongDiscoveryIssuer:
		doc["issuer"] = "https://impostor.example.com/"
	case PlainTokenEndpoint:
		doc["token_endpoint"] = "http://provider.example.com/token"
	case InsideTokenEndpoint:
		doc["token_endpoint"] = strings.Replace(p.srv.URL, "127.0.0.1", "localhost", 1) + "/inside"
	case OnlySharedKeys:
		doc["id_token_signing_alg_values_supported"] = []string{"HS256"}
	case PlainChallengeAllowed:
		doc["code_challenge_methods_supported"] = []string{"plain"}
	case HugeDiscovery:
		doc["padding"] = padding()
	}
	reply(w, http.StatusOK, doc)
}

func (p *Provider) keys(w http.ResponseWriter, _ *http.Request) {
	fault := p.count("keys")
	set := map[string]any{"keys": []any{
		jose.JSONWebKey{Key: &p.key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"},
		jose.JSONWebKey{Key: &p.ec.PublicKey, KeyID: "k2", Algorithm: "ES256", Use: "sig"},
		jose.JSONWebKey{Key: &p.other.PublicKey, KeyID: "k3", Algorithm: "RSA-OAEP", Use: "enc"},
	}}
	switch fault {
	case RedirectedKeys:
		w.Header().Set("Location", p.srv.URL+"/inside")
		w.WriteHeader(http.StatusFound)
		return
	case HugeKeys:
		set["padding"] = padding()
	case NoKeys:
		set["keys"] = []any{}
	case WeakKey:
		set["keys"] = []any{jose.JSONWebKey{Key: &p.weak.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}
	}
	reply(w, http.StatusOK, set)
}

// authorize signs in the chosen person at once and sends the browser back.
func (p *Provider) authorize(w http.ResponseWriter, r *http.Request) {
	fault, q := p.count("authorize"), r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	switch {
	case err != nil || back.Scheme != "https" || back.Host == "":
		refuse(w, "invalid_request")
		return
	case q.Get("client_id") != ClientID, q.Get("response_type") != "code", !slices.Contains(strings.Fields(q.Get("scope")), "openid"),
		q.Get("code_challenge_method") != "S256", q.Get("code_challenge") == "", q.Get("state") == "", q.Get("nonce") == "":
		refuse(w, "invalid_request")
		return
	}
	v := url.Values{"state": {q.Get("state")}, "iss": {p.Issuer}}
	switch fault {
	case WrongAnswerIssuer:
		v.Set("iss", "https://impostor.example.com/")
	case NoAnswerIssuer:
		v.Del("iss")
	}
	p.mu.Lock()
	p.last = q
	if fault == Deny {
		v.Set("error", "access_denied")
	} else {
		code := rand.Text()
		p.codes[code] = grant{redirect: q.Get("redirect_uri"), challenge: q.Get("code_challenge"), nonce: q.Get("nonce"), person: p.person}
		v.Set("code", code)
	}
	p.mu.Unlock()
	back.RawQuery = v.Encode()
	w.Header().Set("Location", back.String())
	w.WriteHeader(http.StatusFound)
}

// token trades a code for tokens.
func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	fault := p.count("token")
	switch fault {
	case SlowToken:
		select {
		case <-p.free:
		case <-r.Context().Done():
		}
		return
	case RedirectedToken:
		w.Header().Set("Location", p.srv.URL+"/inside")
		w.WriteHeader(http.StatusTemporaryRedirect)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	if err := r.ParseForm(); err != nil {
		refuse(w, "invalid_request")
		return
	}
	id, secret, ok := r.BasicAuth()
	if !ok || id != ClientID || subtle.ConstantTimeCompare([]byte(secret), []byte(ClientSecret)) != 1 {
		refuse(w, "invalid_client")
		return
	}
	code := r.PostFormValue("code")
	p.mu.Lock()
	g, found := p.codes[code]
	delete(p.codes, code) // a code is used at most once, even when the exchange fails
	useEC := p.useEC
	p.mu.Unlock()
	p.hold(r.Context(), fault, found)
	sum := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !found || r.PostFormValue("redirect_uri") != g.redirect || base64.RawURLEncoding.EncodeToString(sum[:]) != g.challenge {
		refuse(w, "invalid_grant")
		return
	}
	idToken, err := p.sign(fault, useEC, p.claims(fault, g))
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	out := map[string]any{"access_token": rand.Text(), "token_type": "Bearer", "expires_in": 300, "id_token": idToken}
	switch fault {
	case NoIDToken:
		delete(out, "id_token")
	case HugeToken:
		out["padding"] = padding()
	}
	reply(w, http.StatusOK, out)
}

// hold does what SlowUnknownCode asks of the exchange of a code the provider never gave: it tells Holds and keeps it until
// Release, the provider's end or the client's giving up.
func (p *Provider) hold(ctx context.Context, fault Fault, issued bool) {
	if issued || fault != SlowUnknownCode {
		return
	}
	select {
	case p.holds <- struct{}{}:
	default:
	}
	select {
	case <-p.held:
	case <-p.free:
	case <-ctx.Done():
	}
}

// claims are the claims of an ID token: the groups and the address are there so a test can prove they are kept nowhere.
func (p *Provider) claims(fault Fault, g grant) map[string]any {
	now := p.now()
	c := map[string]any{
		"iss": p.Issuer, "sub": g.person, "aud": ClientID, "nonce": g.nonce, "iat": now.Unix(), "exp": now.Add(5 * time.Minute).Unix(),
		"auth_time": now.Unix(), "email": "alex@example.com", "email_verified": true, "groups": []string{"example-admins"},
	}
	switch fault {
	case WrongNonce:
		c["nonce"] = "another"
	case NoNonce:
		delete(c, "nonce")
	case WrongAudience:
		c["aud"] = "another-client"
	case TwoAudiences:
		c["aud"], c["azp"] = []string{ClientID, "another-client"}, ClientID
	case WrongAuthorizedParty:
		c["azp"] = "another-client"
	case WrongIssuer:
		c["iss"] = "https://impostor.example.com/"
	case NoSubject:
		c["sub"] = ""
	case LongSubject:
		c["sub"] = strings.Repeat("s", 256)
	default:
		misdate(c, fault, now)
	}
	return c
}

// misdate gives the claims the wrong time the fault asks for.
func misdate(c map[string]any, fault Fault, now time.Time) {
	switch fault {
	case Expired:
		c["exp"] = now.Add(-2 * time.Minute).Unix()
	case JustExpired:
		c["exp"] = now.Add(-30 * time.Second).Unix()
	case NoIssueTime:
		delete(c, "iat")
	case OldIssueTime:
		c["iat"] = now.Add(-time.Hour).Unix()
	case FutureIssueTime:
		c["iat"] = now.Add(2 * time.Minute).Unix()
	case NoAuthTime:
		delete(c, "auth_time")
	case OldAuthTime:
		c["auth_time"] = now.Add(-30 * time.Minute).Unix()
	case FutureAuthTime:
		c["auth_time"] = now.Add(time.Hour).Unix()
	}
}

func (p *Provider) sign(fault Fault, useEC bool, claims map[string]any) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	if fault == NotSigned {
		enc := base64.RawURLEncoding
		return enc.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + enc.EncodeToString(payload) + ".", nil
	}
	key := jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: p.key, KeyID: "k1"}}
	switch {
	case fault == SignedWithTheSecret:
		// What a provider with no signing key does: an HMAC with the client's secret, padded to the length the algorithm needs.
		key = jose.SigningKey{Algorithm: jose.HS256, Key: []byte(ClientSecret + strings.Repeat("0", 32))}
	case fault == SignedWithAnotherKey:
		key.Key = jose.JSONWebKey{Key: p.other, KeyID: "k1"}
	case fault == WeakKey:
		key.Key = jose.JSONWebKey{Key: p.weak, KeyID: "k1"}
	case useEC:
		key = jose.SigningKey{Algorithm: jose.ES256, Key: jose.JSONWebKey{Key: p.ec, KeyID: "k2"}}
	}
	signer, err := jose.NewSigner(key, (&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(payload)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}
