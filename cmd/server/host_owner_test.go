package main

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

const acmeMembers = "/v1/organizations/acme/members"

// hostOwner is acme with the Owner that create-organization made, who registered a passkey with a code of recovery-code: their browser has
// just proven it.
func hostOwner(t *testing.T, s setup, r *running) *ownerSession {
	t.Helper()
	if code, _, errOut := createOrganizationOf(t, s, "-slug", "acme", "-name", "Acme", "-reason", "first run"); code != 0 {
		t.Fatalf("create-organization: exit %d, %q", code, errOut)
	}
	var out strings.Builder
	args := append([]string{"recovery-code"}, s.hostArgs()...)
	if code := run(t.Context(), t.Context(), append(args, "-organization", "acme", "-owner", "-reason", access.RecoveryLostPasskeys), &out, io.Discard, wiring{}); code != 0 {
		t.Fatalf("recovery-code: exit %d", code)
	}
	b := map[string]string{}
	status, body := r.browse(b, "POST", "/v1/access/member/recovery/start", map[string]string{"code": strings.TrimSpace(out.String())})
	var o access.CreationOptions
	if err := json.Unmarshal(body, &o); status != 200 || err != nil {
		t.Fatalf("start the recovery: %d %s", status, body)
	}
	handle, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	owner := &ownerSession{cookies: b, auth: webauthntest.New(publicOrigin, "launchway.test")}
	passkey, reg, err := owner.auth.Register(o.Challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	owner.passkey = passkey
	r.wants(t, owner, 204, "POST", "/v1/access/member/recovery/finish", map[string]any{"credential": reg})
	r.signIn(t, owner, "acme")
	owner.stepUp(t, r)
	return owner
}

// signIn signs the browser of the person in to the Organization with their passkey.
func (r *running) signIn(t *testing.T, o *ownerSession, slug string) {
	t.Helper()
	var options access.RequestOptions
	if err := json.Unmarshal(r.wants(t, o, 200, "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": slug}), &options); err != nil {
		t.Fatal(err)
	}
	as, err := o.auth.Assert(options.Challenge, o.passkey)
	if err != nil {
		t.Fatal(err)
	}
	r.wants(t, o, 204, "POST", "/v1/access/member/sign-in/finish", map[string]any{"credential": as})
}

// wants makes the request in the person's browser and fails the test unless the answer has the status.
func (r *running) wants(t *testing.T, o *ownerSession, status int, method, path string, body any) []byte {
	t.Helper()
	got, answer := r.browse(o.cookies, method, path, body)
	if got != status {
		t.Fatalf("%s %s: %d %s, want %d", method, path, got, answer, status)
	}
	return answer
}

// linksAProvider connects the provider, turns it on and links the Owner's account there.
func linksAProvider(t *testing.T, r *running, o *ownerSession, issuer string) {
	t.Helper()
	const connections = "/v1/organizations/acme/identity-connections"
	var c access.IdentityConnectionJSON
	if err := json.Unmarshal(r.wants(t, o, 201, "POST", connections, map[string]string{"name": "Example ID", "issuer": issuer, "client_id": "launchway", "client_secret": "example-client-secret"}), &c); err != nil {
		t.Fatal(err)
	}
	r.wants(t, o, 200, "PUT", connections+"/"+c.ID.String()+"/turn-on", map[string]any{})
	var trip access.ProviderTripJSON
	if err := json.Unmarshal(r.wants(t, o, 200, "POST", "/v1/access/member/identities", map[string]string{"connection": c.ID.String(), "return_to": "/settings"}), &trip); err != nil {
		t.Fatal(err)
	}
	address, err := url.Parse(trip.Address)
	if err != nil {
		t.Fatal(err)
	}
	asked := address.Query()
	r.wants(t, o, 200, "POST", "/v1/access/member/provider/finish", map[string]string{
		"organization": r.member(t, o).Organization.ID.String(), "connection": c.ID.String(), "state": asked.Get("state"), "code": asked.Get("nonce"), "issuer": issuer,
	})
	if linked := r.wants(t, o, 200, "GET", "/v1/access/member/identities", nil); !strings.Contains(string(linked), c.ID.String()) {
		t.Errorf("linked accounts: %s", linked)
	}
}

// An Owner the host's command made does all an Owner does, except be removed or changed here; and they count as an Owner, so the other may go.
func TestAnOwnerTheHostMadeDoesAllAnOwnerDoes(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	issuer, reach := aProvider(t, clk)
	s := newSetup(t)
	r := startOn(t, s, wiring{providerOptions: reach, clock: clk})
	host := hostOwner(t, s, r)
	me := r.member(t, host)

	second, sm := r.invited(t, host.cookies, "acme", "Second Owner", "owner")
	_, viewer := r.invited(t, host.cookies, "acme", "Sam Example", "viewer")
	r.wants(t, host, 204, "PUT", "/v1/access/member/name", map[string]string{"name": "Alex Example"})
	linksAProvider(t, r, host, issuer)
	host.stepUp(t, r)
	r.wants(t, host, 204, "DELETE", acmeMembers+"/"+viewer.Member.String(), nil)

	second.stepUp(t, r)
	_, third := r.invited(t, second.cookies, "acme", "Third Owner", "owner")
	if third.Role != "owner" {
		t.Errorf("the third is %+v", third)
	}
	for name, by := range map[string]*ownerSession{"another Owner": second, "they themselves": host} {
		at := acmeMembers + "/" + me.Member.String()
		removed, demoted := r.wants(t, by, 422, "DELETE", at, nil), r.wants(t, by, 422, "PUT", at+"/role", map[string]string{"role": "viewer"})
		if !strings.Contains(string(removed), "host") || !strings.Contains(string(demoted), "host") {
			t.Errorf("%s: refused with %s and %s", name, removed, demoted)
		}
	}

	r.wants(t, host, 204, "DELETE", acmeMembers+"/"+third.Member.String(), nil)
	r.wants(t, second, 204, "DELETE", acmeMembers+"/"+sm.Member.String(), nil)
	var page access.MemberPage
	if err := json.Unmarshal(r.wants(t, host, 200, "GET", acmeMembers, nil), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || !slices.ContainsFunc(page.Items, func(m access.MemberJSON) bool {
		return m.ID == me.Member && m.Name == "Alex Example" && m.Origin == "host" && m.Role == "owner"
	}) {
		t.Errorf("left are %+v", page.Items)
	}
	r.stop()
	<-r.done
}
