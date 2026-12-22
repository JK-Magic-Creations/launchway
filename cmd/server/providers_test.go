package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// aProvider is an OpenID Connect provider as far as a test here needs one: its document, its keys, and a word for the person sub-alex to
// whoever brings a code, which is the nonce of their request; and the options of a client that reaches it on this machine.
func aProvider(t *testing.T, clk clock.Clock) (issuer string, reach []httpclient.Option) {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		answers := map[string]any{
			"/.well-known/openid-configuration": map[string]any{
				"issuer": srv.URL, "authorization_endpoint": srv.URL + "/authorize", "token_endpoint": srv.URL + "/token", "jwks_uri": srv.URL + "/keys",
				"id_token_signing_alg_values_supported": []string{"EdDSA"},
			},
			"/keys":  map[string]any{"keys": []any{map[string]string{"kty": "OKP", "crv": "Ed25519", "use": "sig", "kid": "k1", "x": base64.RawURLEncoding.EncodeToString(public)}}},
			"/token": map[string]any{"access_token": "example", "token_type": "Bearer", "id_token": wordOf(t, private, clk.Now().Unix(), srv.URL, r.FormValue("code"))},
		}
		w.Header().Set("Content-Type", "application/json")
		if eerr := json.NewEncoder(w).Encode(answers[r.URL.Path]); eerr != nil {
			t.Error(eerr)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL, []httpclient.Option{
		httpclient.WithExtraRoots(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})),
		httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}),
	}
}

// wordOf is the provider's signed word that sub-alex signed in just now.
func wordOf(t *testing.T, key ed25519.PrivateKey, now int64, issuer, nonce string) string {
	t.Helper()
	claims, err := json.Marshal(map[string]any{"iss": issuer, "sub": "sub-alex", "aud": "launchway", "nonce": nonce, "iat": now, "auth_time": now, "exp": now + 300})
	if err != nil {
		t.Error(err)
	}
	enc := base64.RawURLEncoding
	signed := enc.EncodeToString([]byte(`{"alg":"EdDSA","kid":"k1","typ":"JWT"}`)) + "." + enc.EncodeToString(claims)
	return signed + "." + enc.EncodeToString(ed25519.Sign(key, []byte(signed)))
}

// The server gives the identity part what it needs to turn a provider on: on a database with every migration the Owner of an
// Organization connects one and turns it on. A server that does not tell that part which migrations have run refuses it for ever.
func TestTheServerTurnsAProviderOnOnceTheMigrationsHaveRun(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	issuer, reach := aProvider(t, clk)
	s := newSetup(t)
	r := startOn(t, s, wiring{providerOptions: reach, clock: clk})
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	owner := aNamedOrganizationWithItsOwner(t, r, operator, "acme")
	const connections = "/v1/organizations/acme/identity-connections"
	status, body := r.browse(owner.cookies, "POST", connections, map[string]string{"name": "Example ID", "issuer": issuer, "client_id": "launchway", "client_secret": "example-client-secret"})
	var c access.IdentityConnectionJSON
	if err := json.Unmarshal(body, &c); status != 201 || err != nil || c.State != "off" {
		t.Fatalf("connect: %d %s", status, body)
	}
	status, body = r.browse(owner.cookies, "PUT", connections+"/"+c.ID.String()+"/turn-on", map[string]any{})
	if err := json.Unmarshal(body, &c); status != 200 || err != nil || c.State != "on" {
		t.Errorf("turn on: %d %s", status, body)
	}
}

func TestTheNetworksOfProvidersAreNamedAndNarrow(t *testing.T) {
	const one, two = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91", "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a92"
	got, err := parseProviderNetworks("ID.example.internal:443=192.0.2.7/32, id.example.internal:443=2001:db8::7/128,id.example.internal:8443=198.51.100.0/24@" + one + "+" + two)
	if err != nil || len(got) != 2 || got[0].Address != "id.example.internal:443" || len(got[0].Networks) != 2 || len(got[0].Organizations) != 0 ||
		got[1].Address != "id.example.internal:8443" || got[1].Networks[0].String() != "198.51.100.0/24" || len(got[1].Organizations) != 2 || got[1].Organizations[1].String() != two {
		t.Errorf("%v %v", got, err)
	}
	if got, err = parseProviderNetworks(""); err != nil || len(got) != 0 {
		t.Errorf("nothing given: %v %v", got, err)
	}
	for _, bad := range []string{
		"id.example.internal:443", "id.example.internal:443=", ":443=192.0.2.0/24", "192.0.2.0/24", "id.example.internal:443=192.0.2.7", "id.example.internal=192.0.2.7/32",
		"id.example.internal:0=192.0.2.7/32", "id.example.internal:65536=192.0.2.7/32", "id.example.internal:0443=192.0.2.7/32", "id.example.internal:https=192.0.2.7/32",
		"https://id.example.internal:443=192.0.2.7/32", "id.example.internal/x:443=192.0.2.7/32", "id.example.internal:443=10.0.0.0/8", "id.example.internal:443=0.0.0.0/0",
		"id.example.internal:443=127.0.0.1/32", "id.example.internal:443=169.254.169.254/32", "id.example.internal:443=::1/128", "id.example.internal:443=fe80::/112",
		"id.example.internal:443=::ffff:127.0.0.1/128", "id.example.internal:443=192.0.2.7/32@", "id.example.internal:443=192.0.2.7/32@acme", "id.example.internal:443=192.0.2.7/32@" + one + "+",
		"id.example.internal:443=192.0.2.7/32,id.example.internal:443=192.0.2.8/32@" + one,
	} {
		if got, err = parseProviderNetworks(bad); !errors.Is(err, errProviderNetwork) {
			t.Errorf("%q: %v %v", bad, got, err)
		}
	}
}
