package access_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	membersPath = "/v1/organizations/acme/members"
	roleStepUp  = "/v1/organizations/acme/members/%s/role"
)

// as is the header of a request that carries the token.
func as(m access.Minted) []string { return []string{"Authorization", "Bearer " + m.Text} }

// problemOf is the answer of a refusal without what differs from one request to the next (the request's id).
func problemOf(t *testing.T, r reply) map[string]any {
	t.Helper()
	var p map[string]any
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	for _, k := range []string{"request_id", "instance", "trace_id"} {
		delete(p, k)
	}
	return p
}

// A bearer token is served only where the contract says it is accepted: on a route that says so it is the holder, and on one that
// does not (a route that asks for a recent passkey) it is no credential at all, the same refusal as no credential, whoever holds it.
func TestABearerIsRefusedOnARouteThatDoesNotSayItAccepts(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	b := newBrowser("192.0.2.30")
	if r := tw.a.do(b, "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Fatalf("a token on a route that accepts one: %d %s", r.status, r.body)
	}
	path := strings.Replace(roleStepUp, "%s", tw.member.ID.String(), 1)
	none := tw.a.do(newBrowser("192.0.2.31"), "PUT", path, map[string]string{"role": "viewer"})
	got := tw.a.do(b, "PUT", path, map[string]string{"role": "viewer"}, as(m)...)
	if got.status != 401 || got.code(t) != "unauthenticated" || none.status != 401 {
		t.Fatalf("a token on a route that does not accept one: %d %s", got.status, got.body)
	}
	if a, b := problemOf(t, got), problemOf(t, none); !equal(a, b) {
		t.Errorf("a refused token is not the answer of no credential:\n%v\n%v", a, b)
	}
	// A token for a route of the person's own account is no more accepted.
	if r := tw.a.do(b, "GET", "/v1/access/member/me", nil, as(m)...); r.status != 401 {
		t.Errorf("a token on the member's own account: %d %s", r.status, r.body)
	}
}

func equal(a, b map[string]any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// A request with a bearer token and a cookie of the route's kind, or the other kind, is refused whichever the cookie holds: a program
// never acts as two callers, and the browser's cookie is not taken for the token's holder.
func TestACookieAndABearerTogetherAreRefused(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	session, err := tw.a.svc.AddMemberForTest(t.Context(), tw.org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{access.PersonCookie, access.SessionCookie} {
		for _, value := range []string{session, "not-a-session", access.NewTokenText(t)} {
			b := newBrowser("192.0.2.32")
			b.cookies[name] = value
			if r := tw.a.do(b, "GET", membersPath, nil, as(m)...); r.status != 401 {
				t.Errorf("a token and the cookie %s with %.8q: %d %s", name, value, r.status, r.body)
			}
		}
	}
	// Neither alone is refused: the cookie is a session, the token a token.
	b := newBrowser("192.0.2.33")
	b.cookies[access.PersonCookie] = session
	if r := tw.a.do(b, "GET", membersPath, nil); r.status != 200 {
		t.Errorf("the session alone: %d %s", r.status, r.body)
	}
	if r := tw.a.do(newBrowser("192.0.2.34"), "GET", membersPath, nil, as(m)...); r.status != 200 {
		t.Errorf("the token alone: %d %s", r.status, r.body)
	}
	// Two Authorization headers are no token, and nor is one that is not a bearer's.
	two := newBrowser("192.0.2.35")
	if r := tw.a.do(two, "GET", membersPath, nil, "Authorization", "Basic "+m.Text); r.status != 401 {
		t.Errorf("the token as a basic credential: %d", r.status)
	}
	if r := tw.a.do(two, "GET", membersPath, nil, "Authorization", "Bearer "+m.Text+" x"); r.status != 401 {
		t.Errorf("the token and a word after it: %d", r.status)
	}
}

// A bearer token needs neither an Origin nor the CSRF header, which defend a cookie; the same request with the session cookie
// still needs both.
func TestABearerNeedsNoOriginOrCSRFHeader(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.member, "owner", access.PersonalLife)
	session, err := tw.a.svc.AddMemberForTest(t.Context(), tw.org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	pools := "/v1/organizations/acme/station-pools"
	bare := []string{"Origin", "", access.CSRFHeader, ""}
	if r := tw.a.do(newBrowser("192.0.2.36"), "POST", pools, map[string]string{"name": "build"}, append(as(m), bare...)...); r.status != 201 {
		t.Errorf("a token with no Origin and no CSRF header: %d %s", r.status, r.body)
	}
	b := newBrowser("192.0.2.37")
	b.cookies[access.PersonCookie] = session
	if r := tw.a.do(b, "POST", pools, map[string]string{"name": "other"}, bare...); r.status != 401 {
		t.Errorf("a session with no Origin and no CSRF header: %d %s", r.status, r.body)
	}
	if r := tw.a.do(b, "POST", pools, map[string]string{"name": "other"}); r.status != 201 {
		t.Errorf("a session with both: %d %s", r.status, r.body)
	}
}

// What a token may do is its grant within its holder's rights, as both are now: for every role a token was made with, every role
// its holder holds and every permission of the catalogue, it is allowed exactly what both roles hold, never what the grant alone holds.
func TestATokensRightsAreItsGrantWithinItsHoldersRights(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	catalogue := permissions(t)
	holds := func(role, perm string) bool {
		for _, p := range catalogue {
			if p.Name == perm {
				for _, r := range p.Roles {
					if r == role {
						return true
					}
				}
			}
		}
		return false
	}
	org := tw.scope.Organization()
	type holder struct {
		who  access.TokenHolder
		kind entry.ActorKind
		role string
	}
	holders := []holder{{tw.member, entry.ActorPerson, "owner"}}
	viewer, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	holders = append(holders, holder{access.TokenHolder{Kind: access.HolderMember, ID: viewer}, entry.ActorPerson, "viewer"})
	for _, role := range []string{"viewer", "reporter", "developer", "maintainer", "billing", "auditor"} {
		var id uuid.UUID
		write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			id, err = tw.a.svc.AddServiceAccountForTest(ctx, tx, tw.scope, "service", "svc-"+role, role)
			return err
		})
		holders = append(holders, holder{access.TokenHolder{Kind: access.HolderService, ID: id}, entry.ActorService, role})
	}
	checked := 0
	for _, h := range holders {
		for _, grant := range contract.BuiltInRoles() {
			if h.who.Kind == access.HolderService && (grant == "owner" || grant == "people_admin") {
				continue // a service token is never made with them: the table refuses it
			}
			m := tw.mint(t, tw.a, h.who, grant, access.ServiceLife)
			p := api.Principal{ID: h.who.ID, Kind: h.kind, Via: entry.ViaToken, TokenRef: m.ID, Organization: tw.org.String()}
			for _, perm := range catalogue {
				if perm.Held != "organization" {
					continue
				}
				want := holds(grant, perm.Name) && holds(h.role, perm.Name)
				err := tw.a.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p, Permission: perm.Name, Organization: org})
				if want != (err == nil) {
					t.Errorf("%s holding %s, a token of %s, %s: allowed %v, want %v (%v)", h.kind, h.role, grant, perm.Name, err == nil, want, err)
				}
				checked++
			}
		}
	}
	if checked < 300 {
		t.Fatalf("only %d cases were checked", checked)
	}
}

// A service account that is disabled is refused on every server within two seconds: its tokens end with it, and what a server knew of
// its role is forgotten.
func TestADisabledServiceAccountsTokensAreRefusedOnEveryServer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	servers := []*server{tw.a, tw.w.server(), tw.w.server()}
	for _, s := range servers {
		s.run()
	}
	tw.w.tick(servers...)
	m := tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
	for i, s := range servers {
		if r := s.do(newBrowser("192.0.2.40"), "GET", membersPath, nil, as(m)...); r.status != 200 {
			t.Fatalf("server %d, before: %d %s", i, r.status, r.body)
		}
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.DisableServiceAccountForTest(ctx, tx, tw.scope, tw.service.ID)
	})
	tw.w.tick(servers...)
	tw.w.tick(servers...)
	for i, s := range servers {
		if r := s.do(newBrowser("192.0.2.41"), "GET", membersPath, nil, as(m)...); r.status != 401 {
			t.Errorf("server %d, two seconds after: %d %s", i, r.status, r.body)
		}
	}
}

// The check of the token itself does not say whether its holder is still active: the request does. A token whose holder is gone, or
// whose account is disabled, with the token itself not ended, is refused by the Authorizer at the first request that reads the holder
// again, and by none that answers from memory for longer than the memory is trusted.
func TestATokenOfAHolderThatIsNoLongerActiveIsRefusedByTheAuthorizer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	m := tw.mint(t, tw.a, tw.service, "developer", access.ServiceLife)
	p := api.Principal{ID: tw.service.ID, Kind: entry.ActorService, Via: entry.ViaToken, TokenRef: m.ID, Organization: tw.org.String()}
	ask := api.AuthzRequest{Principal: p, Permission: "member.read", Organization: tw.scope.Organization()}
	if err := tw.a.svc.Authorize(t.Context(), ask); err != nil {
		t.Fatalf("an active account: %v", err)
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		return tw.a.svc.DisableServiceAccountWithoutItsTokensForTest(ctx, tx, tw.scope, tw.service.ID)
	})
	// The role was read less than maxAge ago and the memory is trusted only while the feed is read; with no feed, it is read again.
	tw.w.clk.Advance(time.Minute)
	if _, err := tw.a.svc.VerifyTokenForTest(t.Context(), m.Text); err != nil {
		t.Fatalf("the token itself is still good, which is why the Authorizer must refuse: %v", err)
	}
	if err := tw.a.svc.Authorize(t.Context(), ask); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a disabled account: %v", err)
	}
	if r := tw.a.do(newBrowser("192.0.2.42"), "GET", membersPath, nil, as(m)...); r.status != 404 {
		t.Errorf("a disabled account's token on a route: %d %s", r.status, r.body)
	}
}

// A member's token follows its holder: an Owner whose token was made with the Owner's own role loses what only an Owner may do when
// demoted, on the next request after the feed, and a token made with a lesser role never held more.
func TestAMembersTokenFollowsTheirRoleOnEveryServer(t *testing.T) {
	tw := newTokenWorld(t, "acme")
	b := tw.w.server()
	tw.a.run()
	b.run()
	tw.w.tick(tw.a, b)
	second, err := tw.a.svc.AddBareMemberForTest(asOperator(t), tw.org, "owner")
	if err != nil {
		t.Fatal(err)
	}
	holder := access.TokenHolder{Kind: access.HolderMember, ID: second}
	grantsOwner := tw.mint(t, tw.a, holder, "owner", access.PersonalLife)
	grantsViewer := tw.mint(t, tw.a, holder, "viewer", access.PersonalLife)
	pools := "/v1/organizations/acme/station-pools"
	for name, m := range map[string]access.Minted{"an owner's token": grantsOwner, "a viewer's": grantsViewer} {
		for _, s := range []*server{tw.a, b} {
			if r := s.do(newBrowser("192.0.2.43"), "GET", pools, nil, as(m)...); name == "an owner's token" && r.status != 200 {
				t.Fatalf("%s before the demotion: %d %s", name, r.status, r.body)
			}
		}
	}
	write(t, tw.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := tw.a.svc.ChangeRole(ctx, tx, tw.scope, second, access.RoleViewer)
		return err
	})
	tw.w.tick(tw.a, b)
	tw.w.tick(tw.a, b)
	for i, s := range []*server{tw.a, b} {
		if r := s.do(newBrowser("192.0.2.44"), "GET", pools, nil, as(grantsOwner)...); r.status != 404 {
			t.Errorf("server %d: a demoted owner's token on a route only an Owner may call: %d %s", i, r.status, r.body)
		}
		if r := s.do(newBrowser("192.0.2.45"), "GET", membersPath, nil, as(grantsOwner)...); r.status != 200 {
			t.Errorf("server %d: a demoted owner's token on a route a viewer may call: %d %s", i, r.status, r.body)
		}
	}
}
