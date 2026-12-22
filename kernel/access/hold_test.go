package access_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const inAcme = "/v1/organizations/acme"

// A request that was let in while a removal was being made waits for it in its own transaction, and then does nothing: for everything that
// makes a credential, a way in or a role, within an Organization and in the person's own account.
func TestWhatIsMadeBesideARemovalIsNotMade(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, boss := s.memberMe(owner)
	_, _, _, other := s.invited(owner, "Lee Example", "viewer")
	pool := read[access.Pool](t, must(t, s.do(owner, "POST", inAcme+"/station-pools", map[string]string{"name": "linux"}), 201))
	srv := read[access.RoleServerView](t, must(t, s.do(owner, "POST", inAcme+"/role-servers", map[string]string{"role": "devices", "name": "east"}), 201))
	account := read[access.ServiceAccountJSON](t, must(t, s.do(owner, "POST", inAcme+"/service-accounts", map[string]string{"name": "deployer", "kind": "service", "role": "viewer"}), 201))
	for name, c := range map[string]struct {
		method, path string
		body         any
	}{
		"an API token":            {"POST", inAcme + "/tokens", map[string]any{"name": "tool", "role": "viewer"}},
		"a service account":       {"POST", inAcme + "/service-accounts", map[string]string{"name": "late", "kind": "service", "role": "viewer"}},
		"a service account token": {"POST", inAcme + "/service-accounts/" + account.ID.String() + "/tokens", map[string]any{"name": "late", "role": "viewer"}},
		"a deploy key":            {"POST", inAcme + "/deploy-keys", map[string]any{"name": "late", "public_key": newEd25519Line(t), "repositories": []string{uuid.NewString()}}},
		"a Station pool":          {"POST", inAcme + "/station-pools", map[string]string{"name": "late"}},
		"a Station's join code":   {"POST", inAcme + "/station-pools/" + pool.ID.String() + "/join-codes", map[string]any{"labels": []string{}, "uses": 1}},
		"a role server":           {"POST", inAcme + "/role-servers", map[string]string{"role": "devices", "name": "late"}},
		"a role server's code":    {"POST", inAcme + "/role-servers/" + srv.ID.String() + "/join-codes", map[string]any{"uses": 1}},
		"a connection":            {"POST", connections, map[string]string{"name": "Late ID", "issuer": "https://id.example.com", "client_id": "launchway", "client_secret": "a-sample-secret"}},
		"an invitation":           {"POST", invitations, map[string]string{"name": "Late", "role": "owner"}},
		"a role":                  {"PUT", members + "/" + other.Member.String() + "/role", map[string]string{"role": "owner"}},
		"an SSH key of their own": {"POST", "/v1/access/member/ssh-keys", map[string]string{"name": "late", "public_key": newEd25519Line(t)}},
		"a name of their own":     {"PUT", "/v1/access/member/name", map[string]string{"name": "Late"}},
	} {
		t.Run(name, func(t *testing.T) {
			sam, a, key, me := s.invited(owner, "Sam Example", "owner")
			s.memberStepUp(sam, a, key)
			var blocked bool
			var answer func() reply
			ask := func() {
				blocked, answer = w.whileWaiting(func() reply { return s.do(sam, c.method, c.path, c.body) })
			}
			write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
				if err := s.svc.RemoveMember(ctx, tx, scope, boss.Member, me.Member); err != nil {
					return err
				}
				ask()
				return nil
			})
			if !blocked {
				t.Error("it did not wait for the removal")
			}
			if r := answer(); r.status != http.StatusNotFound && r.status != http.StatusUnauthorized {
				t.Errorf("after the removal: %d %s", r.status, r.body)
			}
		})
	}
}

// heldPrincipal is the member as the caller of a request with the session of the browser.
func heldPrincipal(b *browser, scope tenancy.Scope, me access.MemberMe) api.Principal {
	return api.Principal{ID: me.Member, Kind: entry.ActorPerson, Via: entry.ViaSession, TokenRef: access.SessionIDForTest(b.cookies[access.PersonCookie]), Organization: scope.Organization().ID().String()}
}

// For every permission of the contract, the hold allows an Owner, refuses a viewer what a viewer may not do once they were demoted, and
// refuses all once they were removed.
func TestTheHoldKnowsADemotionAndARemoval(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, _, _, me := s.invited(owner, "Sam Example", "owner")
	who := heldPrincipal(sam, scope, me)
	wants := func(when string, refusal error, allowed func(roles []string) bool) {
		t.Helper()
		for _, p := range permissions(t) {
			if p.Held != "organization" {
				continue
			}
			err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				return s.svc.HoldCaller(ctx, tx, api.AuthzRequest{Principal: who, Permission: p.Name, Organization: scope.Organization()})
			})
			if want := allowed(p.Roles); want && err != nil || !want && !errors.Is(err, refusal) {
				t.Errorf("%s, %s: %v", when, p.Name, err)
			}
		}
	}
	holds := func(role string) func([]string) bool {
		return func(roles []string) bool { return strings.Contains(" "+strings.Join(roles, " ")+" ", " "+role+" ") }
	}
	wants("an Owner", api.ErrDenied, holds("owner"))
	must(t, s.do(owner, "PUT", members+"/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}), http.StatusNoContent)
	wants("a viewer", api.ErrDenied, holds("viewer"))
	must(t, s.remove(owner, me.Member), http.StatusNoContent)
	// Their session ended with the membership, and is asked about too: they are told what a new request would be told.
	wants("nobody", api.ErrUnauthenticated, func([]string) bool { return false })
}

// The hold refuses a caller whose session or token ended after the request was let in, though the member is an Owner still.
func TestTheHoldKnowsTheEndOfASessionAndOfAToken(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, a, key, me := s.invited(owner, "Sam Example", "owner")
	s.memberStepUp(sam, a, key)
	made := read[access.CreatedToken](t, must(t, s.do(sam, "POST", inAcme+"/tokens", map[string]any{"name": "tool", "role": "owner"}), http.StatusCreated))
	session, token := heldPrincipal(sam, scope, me), heldPrincipal(sam, scope, me)
	token.Via, token.TokenRef = entry.ViaToken, made.ID
	hold := func(who api.Principal) error {
		return wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return s.svc.HoldCaller(ctx, tx, api.AuthzRequest{Principal: who, Permission: "member.manage", Organization: scope.Organization()})
		})
	}
	if one, two := hold(session), hold(token); one != nil || two != nil {
		t.Fatalf("while they stand: %v, %v", one, two)
	}
	must(t, s.do(sam, "POST", inAcme+"/tokens/"+made.ID.String()+"/revoke", map[string]any{}), http.StatusNoContent)
	if err := hold(token); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a revoked token: %v", err)
	}
	must(t, s.do(sam, "POST", "/v1/access/member/sign-out", map[string]any{}), http.StatusNoContent)
	if err := hold(session); !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("a session that ended: %v", err)
	}
}

// Join codes a member issued end with the member, and with the right to issue them, as their invitations do; another's stay.
func TestJoinCodesEndWithWhoIssuedThem(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	pool := read[access.Pool](t, must(t, s.do(owner, "POST", inAcme+"/station-pools", map[string]string{"name": "linux"}), 201))
	srv := read[access.RoleServerView](t, must(t, s.do(owner, "POST", inAcme+"/role-servers", map[string]string{"role": "devices", "name": "east"}), 201))
	issue := func(b *browser) {
		t.Helper()
		must(t, s.do(b, "POST", inAcme+"/station-pools/"+pool.ID.String()+"/join-codes", map[string]any{"labels": []string{}, "uses": 1}), 201)
		must(t, s.do(b, "POST", inAcme+"/role-servers/"+srv.ID.String()+"/join-codes", map[string]any{"uses": 1}), 201)
	}
	ended := func() int {
		kinds := w.ledgerKinds(scope)
		return kinds[access.KindStationCodeVoided] + kinds[access.KindRoleCodeVoided]
	}
	issue(owner)
	for name, lose := range map[string]func(m uuid.UUID) reply{
		"removed": func(m uuid.UUID) reply { return s.remove(owner, m) },
		"demoted": func(m uuid.UUID) reply {
			return s.do(owner, "PUT", members+"/"+m.String()+"/role", map[string]string{"role": "viewer"})
		},
	} {
		sam, a, key, me := s.invited(owner, "Sam Example", "owner")
		s.memberStepUp(sam, a, key)
		issue(sam)
		before := ended()
		must(t, lose(me.Member), http.StatusNoContent)
		if n := ended() - before; n != 2 {
			t.Errorf("%s: %d codes ended, want both of theirs and none of the Owner's", name, n)
		}
	}
	if row := w.entryOf(scope, access.KindMemberRemoved); !strings.Contains(string(row.Facts), `"join_codes_voided":2`) && !strings.Contains(string(row.Facts), `"join_codes_voided": 2`) {
		t.Errorf("recorded %s", row.Facts)
	}
}

// An account someone left signed in at the provider, on a browser others use, accepts nothing: the provider must say the person signed in
// for this.
func TestAnAcceptanceNeedsAFreshSignInAtTheProvider(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	c := w.connect(s, owner, "Example ID")
	_, text := s.inviteTo(owner, "Sam Example", "owner")
	b := newBrowser("192.0.2.88")
	accept := func() reply {
		return s.finish(b, w.trip(s, b, "/v1/access/invitations/provider/start", map[string]string{"invitation": text, "connection": c.String()}))
	}
	w.idp.SignInAs("sub-sam")
	for _, f := range []idprovidertest.Fault{idprovidertest.NoAuthTime, idprovidertest.OldAuthTime} {
		w.idp.Break(f)
		if r := accept(); r.status != 422 || !strings.Contains(string(r.body), "auth_time") {
			t.Errorf("%s: %d %s", f, r.status, r.body)
		}
		if ask := w.idp.LastAsk(); ask.Get("max_age") != "0" || ask.Get("prompt") != "login" {
			t.Errorf("asked %v", ask)
		}
	}
	w.idp.Break(idprovidertest.None)
	must(t, accept(), 200)
}

// The Organization that invited cannot tell from its audit trail whether the person was somebody before: an acceptance with a passkey they
// had leaves the entries one with a new passkey does.
func TestTheTrailDoesNotSayThatAPersonHadAPasskeyBefore(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	a := webauthntest.New(origin, "launchway.test")
	_, _, held := s.owner("beta", a)
	added := func(accept func(text string)) map[string]int {
		_, text := s.inviteTo(owner, "Sam Example", "viewer")
		before := w.ledgerKinds(scope)
		accept(text)
		out := map[string]int{}
		for kind, n := range w.ledgerKinds(scope) {
			if n -= before[kind]; n != 0 {
				out[string(kind)] = n
			}
		}
		return out
	}
	fresh := added(func(text string) {
		if p, r := s.accept(newBrowser("192.0.2.90"), webauthntest.New(origin, "launchway.test"), text); p == nil {
			t.Fatalf("accept: %d %s", r.status, r.body)
		}
	})
	had := added(func(text string) {
		must(t, s.acceptHeld(newBrowser("192.0.2.91"), a, held, text), http.StatusNoContent)
	})
	if len(fresh) == 0 || string(mustJSON(t, fresh)) != string(mustJSON(t, had)) {
		t.Errorf("with a new passkey %v, with one they had %v", fresh, had)
	}
}
