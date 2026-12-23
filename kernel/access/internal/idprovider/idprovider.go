// Package idprovider talks to the OpenID Connect providers of Organizations: it makes the address that starts a sign-in, trades
// the code a provider answers with for an ID token, and says who the token proves. The checks of the token itself (its signature,
// issuer, audience and expiry) are the library's (github.com/coreos/go-oidc); this package decides what is fetched, from where, how
// much of it and for how long, which algorithms count, and the checks the library leaves to its caller (the nonce, one audience, the
// authorized party, the issuer of the answer).
//
// A provider is an address an Organization typed, so every request treats it as hostile: https only, no redirect, a bounded answer,
// a bounded time, and no address inside the installation's network unless its operator allowed
// the issuer's own host and port. Nothing of what a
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
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/google/uuid"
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
	// maxTokenAge is how long ago a token may have been issued: it is traded for a code of this sign-in, which lasts minutes.
	maxTokenAge = 10 * time.Minute
	// maxSubject is the longest subject OpenID Connect allows.
	maxSubject = 255
	// MaxIssuer is the longest issuer accepted.
	MaxIssuer = 256
	// discoveryLife is how long a discovery document is kept, failureLife how long it is remembered that there was none to be had, so a
	// provider that is down holds few places, and discoveries how many of the two are.
	discoveryLife = 10 * time.Minute
	failureLife   = 5 * time.Second
	discoveries   = 256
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

// noAnswer is the one text for a provider that did not answer and for one on an inside address: which of the two it was would tell an
// Organization what is in the installation's network. The log tells the operator (step).
const noAnswer = "The provider could not be reached over https in time. If it is inside the installation's network, the operator has to allow it."

func errUnreachable() error { return problem(ReasonUnreachable, noAnswer) }

// Host is a host inside the installation's network that its operator allows a provider to be on.
type Host struct {
	// Address is the host and its port, as in id.example.internal:443.
	Address string
	// Networks are what its address must be in.
	Networks []netip.Prefix
	// Organizations are the ones that may connect it; every one may when it is empty.
	Organizations []uuid.UUID
}

// Config is what a Client is made from.
type Config struct {
	Clock clock.Clock
	// Log tells the operator why a provider could not be reached; the default logger when it is nil.
	Log *slog.Logger
	// Private are the hosts inside the installation's network that its operator allows. A provider on any other is refused when it has an
	// inside address.
	Private []Host
	// Options are more options of every HTTP client, such as a test's certificate authority.
	Options []httpclient.Option
}

// Client talks to providers.
type Client struct {
	clock   clock.Clock
	log     *slog.Logger
	public  *httpclient.Client
	private map[string]privateHost

	mu      sync.Mutex
	kept    map[source]kept
	waiting map[uuid.UUID]int
	total   int
	seated  map[seat]int
	queued  map[uuid.UUID]bool
	left    chan struct{}
}

type privateHost struct {
	client        *httpclient.Client
	organizations []uuid.UUID
}

// source is where a document was read: an issuer, and whether it was reached inside, which not every Organization may.
type source struct {
	issuer string
	inside bool
}

// kept is a document, or why there was none.
type kept struct {
	doc document
	err error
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
	c := &Client{clock: cfg.Clock, log: cfg.Log, private: map[string]privateHost{}, kept: map[source]kept{}, waiting: map[uuid.UUID]int{}, seated: map[seat]int{}, queued: map[uuid.UUID]bool{}, left: make(chan struct{})}
	if c.log == nil {
		c.log = slog.Default()
	}
	base := append(slices.Clone(cfg.Options), httpclient.WithMaxRedirects(0))
	var err error
	if c.public, err = httpclient.New(requestTime, base...); err != nil {
		return nil, err
	}
	for _, h := range cfg.Private {
		opts := slices.Clone(base)
		for _, r := range h.Networks {
			opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "identity provider " + h.Address, Prefix: r}))
		}
		p := privateHost{organizations: h.Organizations}
		if p.client, err = httpclient.New(requestTime, opts...); err != nil {
			return nil, err
		}
		c.private[strings.ToLower(h.Address)] = p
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

// Party is this installation as a client of one provider: the connection of an Organization.
type Party struct {
	Organization, Connection uuid.UUID
	Issuer, ClientID, Secret string
	// Return is the exact address the provider sends the browser back to.
	Return string
	// From is the client address of the caller the step is for, as the API read it (api.Call.ClientAddress); empty for a step that
	// is for no caller's address.
	From string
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
func (c *Client) Check(ctx context.Context, p Party) error {
	return c.step(ctx, p, func(ctx context.Context, r reach) error {
		c.forget(r.source)
		doc, err := c.discover(ctx, r)
		if err != nil {
			return err
		}
		_, err = c.keys(ctx, r, doc)
		return err
	})
}

// Address is where the browser goes to sign in. It takes a place only when the provider's document has to be fetched.
func (c *Client) Address(ctx context.Context, p Party, a Ask) (string, error) {
	doc, known, err := c.recall(c.reach(p).source)
	if !known {
		err = c.step(ctx, p, func(ctx context.Context, r reach) (ferr error) {
			doc, ferr = c.discover(ctx, r)
			return ferr
		})
	}
	if err != nil {
		return "", err
	}
	opts := []oauth2.AuthCodeOption{oidc.Nonce(a.Nonce), oauth2.S256ChallengeOption(a.Verifier)}
	if a.Fresh {
		// Some providers honour one and some the other. Neither is believed: the time in the token is.
		opts = append(opts, oauth2.SetAuthURLParam("max_age", "0"), oauth2.SetAuthURLParam("prompt", "login"))
	}
	return config(p, doc).AuthCodeURL(a.State, opts...), nil
}

// Exchange trades the code for an ID token and verifies it.
func (c *Client) Exchange(ctx context.Context, p Party, a Answer) (Proof, error) {
	place, err := c.Hold(ctx, p)
	if err != nil {
		return Proof{}, err
	}
	defer place.Free()
	return place.Exchange(ctx, p, a)
}

// Exchange is Client.Exchange in a place held already, for the party of the connection it was held for.
func (h *Place) Exchange(ctx context.Context, p Party, a Answer) (Proof, error) {
	c := h.c
	var out Proof
	err := c.run(ctx, p, func(ctx context.Context, r reach) error {
		doc, err := c.discover(ctx, r)
		if err != nil {
			return err
		}
		// The issuer in the answer (RFC 9207), when there is one or the provider says it always sends one, must be this provider's: it
		// tells an answer of one provider from an answer another provider caused.
		if a.Issuer != "" && a.Issuer != p.Issuer || a.Issuer == "" && doc.AnswersIssuers {
			return ErrRefused
		}
		raw, err := c.trade(ctx, r, p, doc, a)
		if err != nil {
			return err
		}
		out, err = c.verify(ctx, r, p, doc, raw, a.Nonce)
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
func (*Client) trade(ctx context.Context, r reach, p Party, doc document, a Answer) (string, error) {
	client := r.to(doc.Token).HTTPClient()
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
func (c *Client) verify(ctx context.Context, r reach, p Party, doc document, raw, nonce string) (Proof, error) {
	keys, err := c.keys(ctx, r, doc)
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
		token.IssuedAt.Before(now.Add(-maxTokenAge)), token.IssuedAt.After(now.Add(Leeway)),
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

// recall is what is kept of a source's document: the document for discoveryLife, or why there was none for failureLife.
func (c *Client) recall(s source) (doc document, known bool, err error) {
	now := c.clock.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	k, ok := c.kept[s]
	life := discoveryLife
	if k.err != nil {
		life = failureLife
	}
	if age := now.Sub(k.at); ok && age >= 0 && age < life {
		return k.doc, true, k.err
	}
	return document{}, false, nil
}

// discover returns the provider's document, or why there is none, as recalled or else fetched now.
func (c *Client) discover(ctx context.Context, r reach) (document, error) {
	now := c.clock.Now()
	if doc, known, err := c.recall(r.source); known {
		return doc, err
	}
	doc, err := c.document(ctx, r)
	if err != nil && ctx.Err() != nil {
		// The caller went away: that says nothing of the provider, and nobody may make others believe it is down by going away.
		return document{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.kept) >= discoveries {
		clear(c.kept)
	}
	c.kept[r.source] = kept{doc: doc, err: err, at: now}
	return doc, err
}

func (*Client) document(ctx context.Context, r reach) (document, error) {
	if err := CheckIssuer(r.issuer); err != nil {
		return document{}, err
	}
	var doc document
	if err := r.fetch(ctx, strings.TrimSuffix(r.issuer, "/")+"/.well-known/openid-configuration", &doc); err != nil {
		return document{}, err
	}
	if err := doc.check(r.issuer); err != nil {
		return document{}, err
	}
	return doc, nil
}

func (c *Client) forget(s source) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.kept, s)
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
func (*Client) keys(ctx context.Context, r reach, doc document) ([]crypto.PublicKey, error) {
	var set jose.JSONWebKeySet
	if err := r.fetch(ctx, doc.Keys, &set); err != nil {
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

// reach is how the requests of one step go out. A provider the operator allowed inside is reached there, at its issuer's own host and
// port only: every other address, and every address in the document of any other provider, is a public one.
type reach struct {
	source
	host            string
	private, public *httpclient.Client
}

func (c *Client) reach(p Party) reach {
	r := reach{source: source{issuer: p.Issuer}, host: hostOf(p.Issuer), public: c.public}
	h, ok := c.private[r.host]
	if ok && (len(h.organizations) == 0 || slices.Contains(h.organizations, p.Organization)) {
		r.private, r.inside = h.client, true
	}
	return r
}

// hostOf is the host and port of an https address, empty for a text that is none.
func hostOf(address string) string {
	u, err := secure(address)
	if err != nil {
		return ""
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (r reach) to(address string) *httpclient.Client {
	if r.inside && hostOf(address) == r.host {
		return r.private
	}
	return r.public
}

// fetch reads a JSON document, at most maxAnswer of it.
func (r reach) fetch(ctx context.Context, address string, into any) error {
	resp, err := r.to(address).Get(ctx, address)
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
		return problem(ReasonInside, noAnswer)
	}
	if errors.Is(err, httpclient.ErrRedirect) {
		return errAnswer()
	}
	return errUnreachable()
}

// step runs one step in one of the places of the connection.
func (c *Client) step(ctx context.Context, p Party, fn func(context.Context, reach) error) error {
	place, err := c.Hold(ctx, p)
	if err != nil {
		return err
	}
	defer place.Free()
	return c.run(ctx, p, fn)
}

// run runs a step that holds its place, within stepTime.
func (c *Client) run(ctx context.Context, p Party, fn func(context.Context, reach) error) error {
	ctx, cancel := context.WithTimeout(ctx, stepTime)
	defer cancel()
	err := fn(ctx, c.reach(p))
	var why *Problem
	if errors.As(err, &why) && (why.Reason == ReasonInside || why.Reason == ReasonUnreachable) {
		c.log.WarnContext(ctx, "access: an identity provider could not be reached; inside_address means that its host is inside the network and -identity-provider-networks does not allow it",
			"reason", why.Reason, "issuer", p.Issuer, "organization", p.Organization, "connection", p.Connection)
	}
	return err
}
