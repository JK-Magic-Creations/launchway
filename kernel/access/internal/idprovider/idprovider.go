// Package idprovider talks to the OpenID Connect providers of Organizations: it makes the address that starts a sign-in, trades
// the code a provider answers with for an ID token, and says who the token proves. The checks of the token itself (its signature,
// issuer, audience and expiry) are the library's (github.com/coreos/go-oidc); this package decides what is fetched, from where, how
// much of it and for how long, which algorithms count, and the checks the library leaves to its caller (the nonce, one audience, the
// authorized party, the issuer of the answer).
//
// A provider is an address an Organization typed, so every request treats it as hostile: https only, no redirect, a bounded answer,
// a bounded time, and no address inside the installation's network unless its operator allowed that host by name. Nothing of what a
// provider says is returned beyond the subject and the time of the sign-in: no e-mail address, name, group or token.
package idprovider

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// The bounds on what a provider may make this server do.
const (
	// requestTime bounds one request to a provider, and stepTime every request of one step together: less than a ceremony's request
	// may take, so a slow provider is told apart from a slow server.
	requestTime = 5 * time.Second
	stepTime    = 8 * time.Second
	// maxAnswer is the most of a provider's discovery document or keys that is read. (The library bounds the token's answer to 1 MiB.)
	maxAnswer = 256 << 10
	// maxKeys is the most keys a token is tried against.
	maxKeys = 32
	// minRSABits is the shortest RSA key a token may be signed with.
	minRSABits = 2048
	// Leeway is how far a provider's clock may be from this server's.
	Leeway = time.Minute
	// maxSubject is the longest subject OpenID Connect allows.
	maxSubject = 255
	// MaxIssuer is the longest issuer accepted.
	MaxIssuer = 512
	// discoveryLife is how long a discovery document is kept, and discoveries how many are.
	discoveryLife = 10 * time.Minute
	discoveries   = 256
	// places is how many steps may be waiting for providers at once on one server, and placesEach how many for one issuer, so a slow
	// provider of one Organization cannot hold up the others.
	places     = 64
	placesEach = 8
)

// Problem is why a provider could not be used: its Reason is one of a closed list and its text is written here, so nothing a provider
// answered reaches a person, a log or a ledger.
type Problem struct{ Reason, Text string }

func (p *Problem) Error() string { return "idprovider: " + p.Reason }

// ErrRefused means the provider's answer does not prove who signed in.
var ErrRefused = errors.New("idprovider: the answer proves nothing")

// The reasons of a Problem.
const (
	ReasonAddress     = "address"
	ReasonInside      = "inside_address"
	ReasonUnreachable = "unreachable"
	ReasonBusy        = "busy"
	ReasonAnswer      = "answer"
	ReasonIssuer      = "issuer"
	ReasonAlgorithm   = "algorithm"
	ReasonKeys        = "keys"
	ReasonChallenge   = "challenge"
	ReasonClientAuth  = "client_authentication"
)

func problem(reason, text string) error { return &Problem{Reason: reason, Text: text} }

func errAddress() error {
	return problem(ReasonAddress, "The issuer is an address that starts with https://, with a host and no user, query or fragment, exactly as the provider shows it.")
}

func errAnswer() error {
	return problem(ReasonAnswer, "The provider did not answer with a valid OpenID Connect document. Check the issuer: it is the address before /.well-known/openid-configuration.")
}

func errUnreachable() error {
	return problem(ReasonUnreachable, "The provider could not be reached over https in time.")
}

// Config is what a Client is made from.
type Config struct {
	Clock clock.Clock
	// Private are the hosts inside the installation's network that its operator allows a provider to be on, each with the addresses it
	// may have. A host that is not named is refused when it has an inside address.
	Private map[string][]netip.Prefix
	// Options are more options of every HTTP client, such as a test's certificate authority.
	Options []httpclient.Option
}

// Client talks to providers.
type Client struct {
	clock   clock.Clock
	public  *httpclient.Client
	private map[string]*httpclient.Client

	mu      sync.Mutex
	kept    map[string]kept
	waiting map[string]int
	total   int
}

type kept struct {
	doc document
	at  time.Time
}

// document is what is read of a discovery document.
type document struct {
	Issuer         string   `json:"issuer"`
	Authorization  string   `json:"authorization_endpoint"`
	Token          string   `json:"token_endpoint"`
	Keys           string   `json:"jwks_uri"`
	Algorithms     []string `json:"id_token_signing_alg_values_supported"`
	Challenges     []string `json:"code_challenge_methods_supported"`
	ClientAuth     []string `json:"token_endpoint_auth_methods_supported"`
	AnswersIssuers bool     `json:"authorization_response_iss_parameter_supported"`
}

// New makes a client.
func New(cfg Config) (*Client, error) {
	c := &Client{clock: cfg.Clock, private: map[string]*httpclient.Client{}, kept: map[string]kept{}, waiting: map[string]int{}}
	base := append(slices.Clone(cfg.Options), httpclient.WithMaxRedirects(0))
	var err error
	if c.public, err = httpclient.New(requestTime, base...); err != nil {
		return nil, err
	}
	for host, ranges := range cfg.Private {
		opts := slices.Clone(base)
		for _, r := range ranges {
			opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "identity provider " + host, Prefix: r}))
		}
		if c.private[strings.ToLower(host)], err = httpclient.New(requestTime, opts...); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// algorithms are the only signatures an ID token may have: public-key ones. A token that is not signed, or signed with the client's
// secret (HS256), is refused whatever the provider's document says.
func algorithms() []string {
	return []string{oidc.RS256, oidc.ES256, oidc.PS256, oidc.EdDSA, oidc.RS384, oidc.RS512, oidc.ES384, oidc.ES512, oidc.PS384, oidc.PS512}
}

// CheckIssuer refuses an issuer that is not a plain https address.
func CheckIssuer(issuer string) error {
	if len(issuer) > MaxIssuer {
		return errAddress()
	}
	if u, err := secure(issuer); err != nil || u.RawQuery != "" || strings.HasSuffix(issuer, "?") {
		return errAddress()
	}
	return nil
}

// secure reads an https address with a host, no user and no fragment.
func secure(text string) (*url.URL, error) {
	u, err := url.Parse(text)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.Contains(text, "#") || u.Opaque != "" {
		return nil, errAddress()
	}
	return u, nil
}

// Party is this installation as a client of one provider.
type Party struct {
	Issuer, ClientID, Secret string
	// Return is the exact address the provider sends the browser back to.
	Return string
}

// Ask is what one sign-in carries.
type Ask struct {
	State, Nonce, Verifier string
	// Fresh asks the provider to make the person prove who they are again, whatever session they have with it.
	Fresh bool
}

// Answer is what the browser brought back, with what the sign-in was started with.
type Answer struct {
	Code string
	// Issuer is the iss parameter of the answer, empty when it had none.
	Issuer          string
	Nonce, Verifier string
}

// Proof is who the provider says signed in, and when they proved it (nil when it did not say).
type Proof struct {
	Subject string
	At      *time.Time
}

// Check reads the provider's document and keys and says what is wrong with them.
func (c *Client) Check(ctx context.Context, issuer string) error {
	return c.step(ctx, issuer, func(ctx context.Context) error {
		c.forget(issuer)
		doc, err := c.discover(ctx, issuer)
		if err != nil {
			return err
		}
		_, err = c.keys(ctx, doc)
		return err
	})
}

// Address is where the browser goes to sign in.
func (c *Client) Address(ctx context.Context, p Party, a Ask) (string, error) {
	var out string
	err := c.step(ctx, p.Issuer, func(ctx context.Context) error {
		doc, err := c.discover(ctx, p.Issuer)
		if err != nil {
			return err
		}
		opts := []oauth2.AuthCodeOption{oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier)}
		if a.Fresh {
			// Some providers honour one and some the other. Neither is believed: the time in the token is.
			opts = append(opts, oauth2.SetAuthURLParam("max_age", "0"), oauth2.SetAuthURLParam("prompt", "login"))
		}
		out = config(p, doc).AuthCodeURL(a.State, opts...)
		return nil
	})
	return out, err
}

// Exchange trades the code for an ID token and verifies it.
func (c *Client) Exchange(ctx context.Context, p Party, a Answer) (Proof, error) {
	var out Proof
	err := c.step(ctx, p.Issuer, func(ctx context.Context) error {
		doc, err := c.discover(ctx, p.Issuer)
		if err != nil {
			return err
		}
		// The issuer in the answer (RFC 9207), when there is one or the provider says it always sends one, must be this provider's: it
		// tells an answer of one provider from an answer another provider caused.
		if a.Issuer != "" && a.Issuer != p.Issuer || a.Issuer == "" && doc.AnswersIssuers {
			return ErrRefused
		}
		raw, err := c.trade(ctx, p, doc, a)
		if err != nil {
			return err
		}
		out, err = c.verify(ctx, p, doc, raw, a.Nonce)
		return err
	})
	return out, err
}

func config(p Party, doc document) *oauth2.Config {
	style := oauth2.AuthStyleInHeader
	if len(doc.ClientAuth) > 0 && !slices.Contains(doc.ClientAuth, "client_secret_basic") {
		style = oauth2.AuthStyleInParams
	}
	return &oauth2.Config{ClientID: p.ClientID, ClientSecret: p.Secret, RedirectURL: p.Return, Scopes: []string{oidc.ScopeOpenID},
		Endpoint: oauth2.Endpoint{AuthURL: doc.Authorization, TokenURL: doc.Token, AuthStyle: style}}
}

// trade sends the code to the token endpoint and returns the raw ID token. The cause of a failure is not kept: the library's error
// holds the provider's answer.
func (c *Client) trade(ctx context.Context, p Party, doc document, a Answer) (string, error) {
	client := c.to(doc.Token).HTTPClient()
	token, err := config(p, doc).Exchange(context.WithValue(ctx, oauth2.HTTPClient, client), a.Code, oauth2.VerifierOption(a.Verifier))
	if err != nil {
		var answered *oauth2.RetrieveError
		if errors.As(err, &answered) && answered.Response != nil && answered.Response.StatusCode < http.StatusInternalServerError {
			return "", ErrRefused
		}
		return "", unreachable(err)
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return "", ErrRefused
	}
	return raw, nil
}

// verify has the library check the token's signature, issuer, audience and expiry, and checks the rest.
func (c *Client) verify(ctx context.Context, p Party, doc document, raw, nonce string) (Proof, error) {
	keys, err := c.keys(ctx, doc)
	if err != nil {
		return Proof{}, err
	}
	now := c.clock.Now()
	verifier := oidc.NewVerifier(p.Issuer, &oidc.StaticKeySet{PublicKeys: keys}, &oidc.Config{
		ClientID: p.ClientID, SupportedSigningAlgs: algorithms(), Now: func() time.Time { return now.Add(-Leeway) },
	})
	token, err := verifier.Verify(ctx, raw)
	if err != nil {
		return Proof{}, ErrRefused
	}
	var claims struct {
		AuthorizedParty string      `json:"azp"`
		AuthTime        json.Number `json:"auth_time"`
	}
	if err = token.Claims(&claims); err != nil {
		return Proof{}, ErrRefused
	}
	switch {
	case token.Issuer != p.Issuer,
		len(token.Audience) != 1 || token.Audience[0] != p.ClientID,
		claims.AuthorizedParty != "" && claims.AuthorizedParty != p.ClientID,
		nonce == "" || subtle.ConstantTimeCompare([]byte(token.Nonce), []byte(nonce)) != 1,
		token.Subject == "" || len(token.Subject) > maxSubject:
		return Proof{}, ErrRefused
	}
	proof := Proof{Subject: token.Subject}
	if seconds, nerr := claims.AuthTime.Int64(); nerr == nil && seconds > 0 {
		at := time.Unix(seconds, 0)
		if at.After(now.Add(Leeway)) {
			return Proof{}, ErrRefused
		}
		if at.After(now) {
			at = now
		}
		proof.At = &at
	}
	return proof, nil
}

// discover returns the provider's document, kept for discoveryLife.
func (c *Client) discover(ctx context.Context, issuer string) (document, error) {
	now := c.clock.Now()
	c.mu.Lock()
	k, ok := c.kept[issuer]
	c.mu.Unlock()
	if age := now.Sub(k.at); ok && age >= 0 && age < discoveryLife {
		return k.doc, nil
	}
	if err := CheckIssuer(issuer); err != nil {
		return document{}, err
	}
	var doc document
	if err := c.fetch(ctx, strings.TrimSuffix(issuer, "/")+"/.well-known/openid-configuration", &doc); err != nil {
		return document{}, err
	}
	if err := doc.check(issuer); err != nil {
		return document{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.kept) >= discoveries {
		clear(c.kept)
	}
	c.kept[issuer] = kept{doc: doc, at: now}
	return doc, nil
}

func (c *Client) forget(issuer string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.kept, issuer)
}

// check refuses a document that is another issuer's, or that this client cannot use safely.
func (d document) check(issuer string) error {
	if d.Issuer != issuer {
		return problem(ReasonIssuer, "The provider names another issuer than the one given. Use the issuer exactly as the provider shows it, with or without its last slash.")
	}
	for _, endpoint := range []string{d.Authorization, d.Token, d.Keys} {
		if _, err := secure(endpoint); err != nil {
			return errAnswer()
		}
	}
	if len(d.Algorithms) > 0 && !slices.ContainsFunc(d.Algorithms, func(a string) bool { return slices.Contains(algorithms(), a) }) {
		return problem(ReasonAlgorithm, "The provider signs with the client's secret or not at all. Choose a signing key for this application in the provider.")
	}
	if len(d.Challenges) > 0 && !slices.Contains(d.Challenges, "S256") {
		return problem(ReasonChallenge, "The provider does not take a PKCE challenge with S256, which every sign-in uses.")
	}
	if len(d.ClientAuth) > 0 && !slices.Contains(d.ClientAuth, "client_secret_basic") && !slices.Contains(d.ClientAuth, "client_secret_post") {
		return problem(ReasonClientAuth, "The provider does not take a client secret at its token endpoint.")
	}
	return nil
}

// keys reads the provider's signing keys: public ones only, none meant for encryption, no short RSA key.
func (c *Client) keys(ctx context.Context, doc document) ([]crypto.PublicKey, error) {
	var set jose.JSONWebKeySet
	if err := c.fetch(ctx, doc.Keys, &set); err != nil {
		return nil, err
	}
	var out []crypto.PublicKey
	for _, k := range set.Keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		switch key := k.Key.(type) {
		case *rsa.PublicKey:
			if key.N.BitLen() >= minRSABits {
				out = append(out, key)
			}
		case *ecdsa.PublicKey, ed25519.PublicKey:
			out = append(out, key)
		}
	}
	if len(out) == 0 || len(out) > maxKeys {
		return nil, problem(ReasonKeys, fmt.Sprintf("The provider serves no usable signing key: it needs a public key (RSA of at least %d bits, ECDSA or Ed25519) and at most %d of them.", minRSABits, maxKeys))
	}
	return out, nil
}

// to is the client for the host of an address: a host the operator allowed inside has its own, which reaches only that host's
// addresses.
func (c *Client) to(address string) *httpclient.Client {
	if u, err := url.Parse(address); err == nil {
		if p, ok := c.private[strings.ToLower(u.Hostname())]; ok {
			return p
		}
	}
	return c.public
}

// fetch reads a JSON document, at most maxAnswer of it.
func (c *Client) fetch(ctx context.Context, address string, into any) error {
	resp, err := c.to(address).Get(ctx, address)
	if err != nil {
		return unreachable(err)
	}
	text, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if cerr := resp.Body.Close(); err != nil || cerr != nil {
		return errUnreachable()
	}
	if resp.StatusCode >= http.StatusInternalServerError {
		return errUnreachable()
	}
	if resp.StatusCode != http.StatusOK || len(text) > maxAnswer || json.Unmarshal(text, into) != nil {
		return errAnswer()
	}
	return nil
}

// unreachable says why a request did not get an answer, without its cause's words.
func unreachable(err error) error {
	if errors.Is(err, httpclient.ErrBlockedAddress) {
		return problem(ReasonInside, "The provider is on an address inside the installation's network, which the operator has not allowed.")
	}
	if errors.Is(err, httpclient.ErrRedirect) {
		return errAnswer()
	}
	return errUnreachable()
}

// step runs one step within stepTime, in one of the places for the issuer.
func (c *Client) step(ctx context.Context, issuer string, fn func(context.Context) error) error {
	if !c.enter(issuer) {
		return problem(ReasonBusy, "Too many sign-ins are waiting for this provider. Try again.")
	}
	defer c.leave(issuer)
	ctx, cancel := context.WithTimeout(ctx, stepTime)
	defer cancel()
	return fn(ctx)
}

func (c *Client) enter(issuer string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.total >= places || c.waiting[issuer] >= placesEach {
		return false
	}
	c.total++
	c.waiting[issuer]++
	return true
}

func (c *Client) leave(issuer string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.total--
	if c.waiting[issuer]--; c.waiting[issuer] == 0 {
		delete(c.waiting, issuer)
	}
}
