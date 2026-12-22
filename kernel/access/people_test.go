package access_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// org makes an Organization with its keys.
func (s *server) org(slug string) tenancy.Scope {
	s.t.Helper()
	scope := wall.NewOrganization(s.t, s.cell, slug)
	crypttest.Provision(s.t, s.keys, scope)
	return scope
}

// asOperator is the context of an operator's request.
func asOperator(t testing.TB) context.Context {
	t.Helper()
	return actortest.Operator(t.Context(), uuid.New(), uuid.New())
}

// invite issues the first Owner's invitation of the Organization, as an operator, and returns its text.
func (s *server) invite(scope tenancy.Scope) string {
	s.t.Helper()
	inv, err := s.svc.IssueFirstOwnerInvitation(asOperator(s.t), scope.Organization().ID())
	if err != nil {
		s.t.Fatal(err)
	}
	return inv.Link
}

// accept accepts the invitation in the browser with a new passkey of the authenticator; it returns the passkey, or nil and the
// answer of the step that refused.
func (s *server) accept(b *browser, a *webauthntest.Authenticator, text string) (*webauthntest.Passkey, reply) {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text})
	if start.status != 200 {
		return nil, start
	}
	challenge, handle := creation(s.t, start)
	p, reg, err := a.Register(challenge, handle)
	if err != nil {
		s.t.Fatal(err)
	}
	finish := s.do(b, "POST", "/v1/access/invitations/finish", map[string]any{"credential": reg})
	if finish.status != 204 {
		return nil, finish
	}
	return p, finish
}

// owner makes an Organization and its first Owner, signed in in a new browser.
func (s *server) owner(slug string, a *webauthntest.Authenticator) (tenancy.Scope, *browser, *webauthntest.Passkey) {
	s.t.Helper()
	scope := s.org(slug)
	b := newBrowser("192.0.2.10")
	p, r := s.accept(b, a, s.invite(scope))
	if p == nil {
		s.t.Fatalf("accept: %d %s", r.status, r.body)
	}
	return scope, b, p
}

// memberSignIn signs in to the Organization with the passkey and returns the answer of the last step.
func (s *server) memberSignIn(b *browser, slug string, a *webauthntest.Authenticator, p *webauthntest.Passkey) reply {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": slug})
	if start.status != 200 {
		s.t.Fatalf("start the sign-in: %d %s", start.status, start.body)
	}
	as, err := a.Assert(request(s.t, start), p)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.do(b, "POST", "/v1/access/member/sign-in/finish", map[string]any{"credential": as})
}

// memberMe asks who the browser's member is.
func (s *server) memberMe(b *browser) (int, access.MemberMe) {
	s.t.Helper()
	got := s.do(b, "GET", "/v1/access/member/me", nil)
	var m access.MemberMe
	if got.status == 200 {
		if err := json.Unmarshal(got.body, &m); err != nil {
			s.t.Fatal(err)
		}
	}
	return got.status, m
}

// stepUp proves the member's passkey again.
func (s *server) memberStepUp(b *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey) {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/member/step-up/start", map[string]any{})
	if start.status != 200 {
		s.t.Fatalf("start the step-up: %d %s", start.status, start.body)
	}
	var st access.StartedRequest
	if err := json.Unmarshal(start.body, &st); err != nil {
		s.t.Fatal(err)
	}
	as, err := a.Assert(st.Options.Challenge, p)
	if err != nil {
		s.t.Fatal(err)
	}
	if got := s.do(b, "POST", "/v1/access/member/step-up/finish", map[string]any{"ceremony": st.Ceremony, "credential": as}); got.status != 204 {
		s.t.Fatalf("finish the step-up: %d %s", got.status, got.body)
	}
}

// ledger is the kinds of the committed entries of the Organization, oldest first.
func (w *world) ledger(scope tenancy.Scope) []entry.Row {
	w.t.Helper()
	var out []entry.Row
	err := wall.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		from, until := records.SearchWindow(time.Now()) // the database records entries at its own time
		out, err = records.List(ctx, tx, scope, records.Query{From: from, Until: until, Limit: records.MaxPageSize})
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

func (w *world) ledgerKinds(scope tenancy.Scope) map[entry.Kind]int {
	out := map[entry.Kind]int{}
	for _, r := range w.ledger(scope) {
		out[r.Kind]++
	}
	return out
}

// The invitation's link is accepted once: the person, the passkey, the Owner and the session are made in one transaction and
// recorded in the Organization's ledger in the member's name; the same link again is refused.
func TestAnInvitationMakesTheFirstOwnerOnce(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	scope := s.org("acme")
	text := s.invite(scope)
	b := newBrowser("192.0.2.10")
	if p, r := s.accept(b, a, text); p == nil {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	status, me := s.memberMe(b)
	if status != 200 || me.Role != access.RoleOwner || me.Organization.ID != scope.Organization().ID() || me.Passkeys != 1 {
		t.Fatalf("me: %d %+v", status, me)
	}
	again := newBrowser("192.0.2.11")
	if p, r := s.accept(again, webauthntest.New(origin, "launchway.test"), text); p != nil || r.status != 401 {
		t.Errorf("the link again: %d %s", r.status, r.body)
	}
	kinds := w.ledgerKinds(scope)
	for _, k := range []entry.Kind{access.KindInvitationIssued, access.KindInvitationAccepted, access.KindMemberCreated, access.KindMemberPasskeyAdded, access.KindMemberSession} {
		if kinds[k] != 1 {
			t.Errorf("the ledger has %d of %s: %v", kinds[k], k, kinds)
		}
	}
	for _, r := range w.ledger(scope) {
		if r.Kind == access.KindMemberCreated && (r.Actor.Kind != entry.ActorPerson || r.Actor.Ref != me.Member) {
			t.Errorf("the member's creation is recorded as %+v", r.Actor)
		}
	}
}

// An invitation that expired, one that is wrong, and one whose Organization does not exist are refused the same way; a wrong one
// leaves the right one usable; each address has five tries, then one every ten seconds.
func TestAnInvitationIsRefusedTheSameWayWhateverIsWrong(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	text := s.invite(scope)
	wrong := text[:len(text)-2] + flip(text[len(text)-2:])
	other := s.invite(s.org("other"))
	other = other[:5] + flip(other[5:7]) + other[7:]
	b := newBrowser("192.0.2.20")
	var bodies []string
	for _, bad := range []string{wrong, other, "lwi_" + strings.Repeat("A", 86)} {
		r := s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": bad})
		if r.status != 401 {
			t.Fatalf("%s: %d %s", bad, r.status, r.body)
		}
		bodies = append(bodies, r.code(t))
	}
	if bodies[0] != bodies[1] || bodies[1] != bodies[2] {
		t.Errorf("the refusals differ: %v", bodies)
	}
	// Two tries are left to this address; the sixth is refused without a comparison, even the right link.
	for range 2 {
		if r := s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": wrong}); r.status != 401 {
			t.Fatalf("a wrong try: %d", r.status)
		}
	}
	if r := s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text}); r.status != 401 {
		t.Errorf("a sixth try from the address: %d", r.status)
	}
	if p, r := s.accept(newBrowser("192.0.2.21"), webauthntest.New(origin, "launchway.test"), text); p == nil {
		t.Errorf("the right link from another address: %d %s", r.status, r.body)
	}
	late := s.invite(s.org("late"))
	w.clk.Advance(access.InvitationLife)
	if p, r := s.accept(newBrowser("192.0.2.22"), webauthntest.New(origin, "launchway.test"), late); p != nil || r.status != 401 {
		t.Errorf("an expired invitation: %d", r.status)
	}
}

func flip(s string) string {
	out := []byte(s)
	for i := range out {
		if out[i] == 'A' {
			out[i] = 'B'
		} else {
			out[i] = 'A'
		}
	}
	return string(out)
}

// The secret of an invitation reaches neither the log, nor the installation's trail, nor an Organization's ledger.
func TestTheSecretOfAnInvitationIsNeverWrittenDown(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	text := s.invite(scope)
	b := newBrowser("192.0.2.30")
	s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text[:len(text)-1] + "x"})
	if p, r := s.accept(b, webauthntest.New(origin, "launchway.test"), text); p == nil {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	secret := strings.TrimPrefix(text, "lwi_")[43:]
	facts := []string{w.logs.String()}
	for _, e := range w.trail() {
		facts = append(facts, string(mustJSON(t, e)))
	}
	for _, r := range w.ledger(scope) {
		facts = append(facts, string(r.Facts))
	}
	if contains(secret, facts...) || contains(text, facts...) {
		t.Error("the invitation's secret was written down")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// An operator issues the first Owner's invitation again while the Organization has no member: the earlier link stops working;
// once it has one, no invitation is issued.
func TestAFirstOwnersInvitationIsVoidedByTheNextAndNoneOnceThereIsAMember(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	first := s.invite(scope)
	second := s.invite(scope)
	if p, r := s.accept(newBrowser("192.0.2.40"), webauthntest.New(origin, "launchway.test"), first); p != nil || r.status != 401 {
		t.Errorf("the voided link: %d", r.status)
	}
	if p, r := s.accept(newBrowser("192.0.2.41"), webauthntest.New(origin, "launchway.test"), second); p == nil {
		t.Fatalf("the new link: %d %s", r.status, r.body)
	}
	if _, err := s.svc.IssueFirstOwnerInvitation(asOperator(t), scope.Organization().ID()); !errors.Is(err, access.ErrHasMembers) {
		t.Errorf("with a member: %v", err)
	}
	if n := w.ledgerKinds(scope)[access.KindInvitationIssued]; n != 2 {
		t.Errorf("%d invitations recorded", n)
	}
}

// A route for operators reads only the operator's cookie and a route for people only the person's: the other one, or both at once,
// never lets a caller in as the other kind, and a refusal is the same answer as no cookie at all.
func TestEachRouteReadsOnlyTheCookieOfItsKind(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	s.run()
	w.tick(s)
	a := webauthntest.New(origin, "launchway.test")
	op := newBrowser("192.0.2.50")
	s.setup(op, a)
	_, person, _ := s.owner("acme", a)
	none := s.do(newBrowser("192.0.2.51"), "GET", "/v1/access/me", nil)
	onlyPerson := s.do(person, "GET", "/v1/access/me", nil)
	if onlyPerson.status != 401 || onlyPerson.code(t) != none.code(t) {
		t.Errorf("an operator's route with a person's cookie: %d %s", onlyPerson.status, onlyPerson.body)
	}
	noneMember := s.do(newBrowser("192.0.2.52"), "GET", "/v1/access/member/me", nil)
	onlyOperator := s.do(op, "GET", "/v1/access/member/me", nil)
	if onlyOperator.status != 401 || onlyOperator.code(t) != noneMember.code(t) {
		t.Errorf("a person's route with an operator's cookie: %d %s", onlyOperator.status, onlyOperator.body)
	}
	// The person's cookie under the operator's name, and the reverse, once this server holds both sessions in memory: a session of
	// the other kind is no session.
	s.me(op)
	s.memberMe(person)
	swapped := newBrowser("192.0.2.53")
	swapped.cookies[access.SessionCookie] = person.cookies[access.PersonCookie]
	swapped.cookies[access.PersonCookie] = op.cookies[access.SessionCookie]
	if status, _ := s.me(swapped); status != 401 {
		t.Errorf("a person's session as an operator's cookie: %d", status)
	}
	if status, _ := s.memberMe(swapped); status != 401 {
		t.Errorf("an operator's session as a person's cookie: %d", status)
	}
	both := newBrowser("192.0.2.54")
	both.cookies[access.SessionCookie] = op.cookies[access.SessionCookie]
	both.cookies[access.PersonCookie] = person.cookies[access.PersonCookie]
	if status, me := s.me(both); status != 200 || me.Operator == uuid.Nil {
		t.Errorf("both cookies on an operator's route: %d", status)
	}
	if status, me := s.memberMe(both); status != 200 || me.Role != access.RoleOwner {
		t.Errorf("both cookies on a person's route: %d", status)
	}
}

// An Organization removed while a member's who-am-I is being answered ends that answer as a sign-in that no longer holds: 401,
// which the page takes as signed out, and never a fault of the server.
func TestAMemberOfAnOrganizationThatJustWentAwayIsToldToSignInAgain(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, person, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	for _, gone := range []error{tenancy.ErrNotFound, tenancy.ErrGone} {
		w.orgGone.Store(&gone)
		if status, _ := s.memberMe(person); status != 401 {
			t.Errorf("%v: %d", gone, status)
		}
	}
}

// A member signs in to their Organization only: a passkey that does not exist, a person who is no member and an Organization that
// does not exist are refused the same way, after the same steps.
func TestAMemberSignsInToTheirOrganizationOnly(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, _, p := s.owner("acme", a)
	s.owner("other", webauthntest.New(origin, "launchway.test"))
	if r := s.memberSignIn(newBrowser("192.0.2.60"), "acme", a, p); r.status != 204 {
		t.Fatalf("the member's own Organization: %d %s", r.status, r.body)
	}
	stranger := webauthntest.New(origin, "launchway.test")
	ghost, _, err := stranger.Register(b64(make([]byte, 32)), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	var codes []string
	for name, try := range map[string]func() reply{
		"another Organization": func() reply { return s.memberSignIn(newBrowser("192.0.2.61"), "other", a, p) },
		"no such Organization": func() reply { return s.memberSignIn(newBrowser("192.0.2.62"), "nowhere", a, p) },
		"no such passkey":      func() reply { return s.memberSignIn(newBrowser("192.0.2.63"), "acme", stranger, ghost) },
	} {
		r := try()
		if r.status != 401 {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
		codes = append(codes, r.code(t))
	}
	if codes[0] != codes[1] || codes[1] != codes[2] {
		t.Errorf("the refusals differ: %v", codes)
	}
}

// A member's session reaches its own Organization only, and a route there only when its role holds the route's permission; an
// operator reaches no route of an Organization.
func TestTheAuthorizerHoldsAPersonToTheirOrganizationAndRole(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	op := newBrowser("192.0.2.70")
	s.setup(op, a)
	acme, owner, _ := s.owner("acme", a)
	s.owner("other", webauthntest.New(origin, "launchway.test"))
	if r := s.do(owner, "GET", "/v1/organizations/acme/members", nil); r.status != 200 {
		t.Errorf("the Owner lists the members: %d %s", r.status, r.body)
	}
	if r := s.do(owner, "GET", "/v1/organizations/other/members", nil); r.status != 404 {
		t.Errorf("another Organization: %d", r.status)
	}
	if r := s.do(op, "GET", "/v1/organizations/acme/members", nil); r.status != 401 {
		t.Errorf("an operator in an Organization: %d", r.status)
	}
	p := api.Principal{ID: uuid.New(), Kind: entry.ActorOperator, Via: entry.ViaSession, TokenRef: uuid.New()}
	if err := s.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p, Permission: "operator.account"}); err != nil {
		t.Errorf("an operator on an operator's route: %v", err)
	}
	person := p
	person.Kind = entry.ActorPerson
	for name, req := range map[string]api.AuthzRequest{
		"an operator's route with no permission": {Principal: p},
		"a person on an operator's route":        {Principal: person, Permission: "operator.account"},
		"an operator in an Organization":         {Principal: p, Permission: "member.read", Organization: acme.Organization()},
		"a token":                                {Principal: api.Principal{ID: p.ID, Kind: entry.ActorOperator, Via: entry.ViaToken, TokenRef: p.TokenRef}, Permission: "operator.account"},
		"no session":                             {Principal: api.Principal{ID: p.ID, Kind: entry.ActorOperator, Via: entry.ViaSession}, Permission: "operator.account"},
	} {
		if err := s.svc.Authorize(t.Context(), req); !errors.Is(err, api.ErrDenied) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// recordsNothing is a ledger that writes no entry, for a test of a change of the identity part that records nothing.
type recordsNothing struct{}

func (recordsNothing) Record(context.Context, tenancy.Tx, tenancy.Scope, entry.Entry) error {
	return nil
}

// A change of a member's role that records nothing is not committed: the identity part's call is checked at its end and by the
// database at its commit, exactly like a module's.
func TestARoleChangeThatRecordsNothingIsNotCommitted(t *testing.T) {
	w := newWorld(t)
	one, silent := w.server(), w.serverRecording(recordsNothing{})
	one.run()
	silent.run()
	w.tick(one, silent)
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, p := one.owner("acme", a)
	one.memberStepUp(owner, a, p)
	second := newBrowser("192.0.2.82")
	second.cookies[access.PersonCookie] = w.addMember(one, scope, access.RoleOwner)
	_, theirs := one.memberMe(second)
	if r := silent.do(owner, "PUT", "/v1/organizations/acme/members/"+theirs.Member.String()+"/role", map[string]string{"role": "viewer"}); r.status != 500 {
		t.Fatalf("a role change that records nothing: %d %s", r.status, r.body)
	}
	w.tick(one, silent)
	if _, after := one.memberMe(second); after.Role != access.RoleOwner {
		t.Errorf("the role after a change that recorded nothing: %s", after.Role)
	}
}

// A change of a member's role reaches every server: one that read the old role answers with the new one once it has read the
// feed, and the last Owner keeps the role.
func TestARoleChangeReachesEveryServerAndTheLastOwnerStays(t *testing.T) {
	w := newWorld(t)
	one, two := w.server(), w.server()
	one.run()
	two.run()
	w.tick(one, two)
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, p := one.owner("acme", a)
	status, me := one.memberMe(owner)
	if status != 200 {
		t.Fatal(status)
	}
	one.memberStepUp(owner, a, p)
	if r := one.do(owner, "PUT", "/v1/organizations/acme/members/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}); r.status != 409 {
		t.Errorf("the last Owner made a viewer: %d %s", r.status, r.body)
	}
	second := newBrowser("192.0.2.81")
	// Only a first Owner is invited today: the second member is made by the test.
	other := w.addMember(one, scope, access.RoleOwner)
	second.cookies[access.PersonCookie] = other
	if r := two.do(second, "GET", "/v1/organizations/acme/members", nil); r.status != 200 {
		t.Fatalf("the second Owner on the other server: %d %s", r.status, r.body)
	}
	_, theirs := two.memberMe(second)
	if r := one.do(owner, "PUT", "/v1/organizations/acme/members/"+theirs.Member.String()+"/role", map[string]string{"role": "viewer"}); r.status != 204 {
		t.Fatalf("make the second a viewer: %d %s", r.status, r.body)
	}
	w.tick(one, two)
	if r := two.do(second, "PUT", "/v1/organizations/acme/members/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}); r.status != 404 {
		t.Errorf("a viewer changes a role on the server that knew them as an Owner: %d %s", r.status, r.body)
	}
	if n := w.ledgerKinds(scope)[access.KindMemberRoleChanged]; n != 1 {
		t.Errorf("%d role changes recorded", n)
	}
}

// addMember makes another member of the Organization with the role, signed in, and returns its session's cookie.
func (w *world) addMember(s *server, scope tenancy.Scope, role string) string {
	w.t.Helper()
	token, err := s.svc.AddMemberForTest(w.t.Context(), scope.Organization().ID(), role)
	if err != nil {
		w.t.Fatal(err)
	}
	return token
}

// A suspended Organization is read and not changed, and its members still sign in; once its deletion begins, every server stops
// serving its sessions within 2 seconds (the warning commits with the step), and the end of its deletion ends every session bound
// to it and removes its memberships.
func TestASuspendedOrganizationIsReadAndADeletedOneEndsItsSessions(t *testing.T) {
	w := newWorld(t)
	s, other := w.server(), w.server()
	s.run()
	other.run()
	w.tick(s, other)
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, p := s.owner("acme", a)
	_, me := s.memberMe(owner)
	org := scope.Organization().ID()
	if _, err := w.cell.Suspend(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	if r := s.do(owner, "GET", "/v1/organizations/acme/members", nil); r.status != 200 {
		t.Errorf("read a suspended Organization: %d", r.status)
	}
	s.memberStepUp(owner, a, p)
	if r := s.do(owner, "PUT", "/v1/organizations/acme/members/"+me.Member.String()+"/role", map[string]string{"role": "owner"}); r.code(t) != "organization_suspended" {
		t.Errorf("change a suspended Organization: %d %s", r.status, r.body)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.90"), "acme", a, p); r.status != 204 {
		t.Errorf("sign in to a suspended Organization: %d %s", r.status, r.body)
	}
	if status, _ := other.memberMe(owner); status != 200 {
		t.Fatalf("the other server does not know the session: %d", status)
	}
	if _, err := w.cell.BeginDeletionAlso(t.Context(), org, func(ctx context.Context, tx tenancy.Tx, o tenancy.Organization) error {
		return s.svc.OrganizationGoneIn(ctx, tx, o.ID())
	}); err != nil {
		t.Fatal(err)
	}
	w.tick(s, other)
	w.tick(s, other)
	if status, _ := other.memberMe(owner); status != 401 {
		t.Errorf("a server served a session of an Organization being deleted 2 seconds after: %d", status)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.91"), "acme", a, p); r.status != 401 {
		t.Errorf("sign in to an Organization being deleted: %d", r.status)
	}
	if status, _ := s.memberMe(owner); status != 401 {
		t.Errorf("a session of an Organization being deleted: %d", status)
	}
	if r := s.do(owner, "GET", "/v1/access/member/passkeys", nil); r.status != 401 {
		t.Errorf("the account of a member of an Organization being deleted: %d", r.status)
	}
	for done := false; !done; {
		var err error
		if done, err = wall.SweepBatches(t.Context(), w.cell, org, 100); err != nil {
			t.Fatalf("the sweep: %v", err)
		}
	}
	if n := s.svc.LiveSessionsOf(t.Context(), org); n != 0 {
		t.Errorf("%d sessions left", n)
	}
	if n := s.svc.MembershipsOf(t.Context(), org); n != 0 {
		t.Errorf("%d memberships left", n)
	}
}

// A person never removes their last passkey, and a change of their passkeys needs a recent step-up.
func TestAMembersLastPasskeyStays(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, owner, p := s.owner("acme", a)
	w.clk.Advance(10 * time.Minute)
	list := s.do(owner, "GET", "/v1/access/member/passkeys", nil)
	var keys access.PasskeyList
	if err := json.Unmarshal(list.body, &keys); err != nil || len(keys.Passkeys) != 1 {
		t.Fatalf("%d %s", list.status, list.body)
	}
	path := "/v1/access/member/passkeys/" + keys.Passkeys[0].ID.String()
	if r := s.do(owner, http.MethodDelete, path, nil); r.code(t) != "step_up_required" {
		t.Errorf("without a step-up: %d %s", r.status, r.body)
	}
	s.memberStepUp(owner, a, p)
	if r := s.do(owner, http.MethodDelete, path, nil); r.status != 409 {
		t.Errorf("the last passkey: %d %s", r.status, r.body)
	}
}

// A recovery code the host issues for a member lets the person register a new passkey: every earlier passkey and session of the
// person ends, and the Organization's ledger says so.
func TestAPersonRecoveryCodeReplacesThePasskeysAndEndsTheSessions(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	s.run()
	w.tick(s)
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, p := s.owner("acme", a)
	_, me := s.memberMe(owner)
	beta := s.org("beta")
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	there, err := s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := addSSHKey(t, s, owner, a, p)
	code, err := s.svc.IssuePersonRecoveryCode(t.Context(), scope.Organization().ID(), me.Member, access.RecoveryLostPasskeys, "")
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser("192.0.2.95")
	start := s.do(b, "POST", "/v1/access/member/recovery/start", map[string]string{"code": code})
	if start.status != 200 {
		t.Fatalf("%d %s", start.status, start.body)
	}
	challenge, handle := creation(t, start)
	fresh := webauthntest.New(origin, "launchway.test")
	np, reg, err := fresh.Register(challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.do(b, "POST", "/v1/access/member/recovery/finish", map[string]any{"credential": reg}); r.status != 204 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	w.tick(s)
	if status, _ := s.memberMe(owner); status != 401 {
		t.Errorf("the old session: %d", status)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.96"), "acme", a, p); r.status != 401 {
		t.Errorf("the old passkey: %d", r.status)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.97"), "acme", fresh, np); r.status != 204 {
		t.Errorf("the new passkey: %d", r.status)
	}
	if n := w.ledgerKinds(scope)[access.KindMemberRecovered]; n != 1 {
		t.Errorf("%d recoveries recorded", n)
	}
	// The SSH keys of the person go with the passkeys: a key that was copied cannot reach Git after a recovery.
	requireNoSSHKey(t, s, fingerprint)
	w.tick(s)
	w.recoveryNamesOnlyTheMemberThere(beta, there, scope.Organization().ID(), me.Member)
	// Each ledger counts the sessions that ended in its own Organization only: the person had one in acme and none in beta.
	for want, sc := range map[int64]tenancy.Scope{1: scope, 0: beta} {
		if got := w.sessionsEndedByRecovery(sc); got != want {
			t.Errorf("%s says %d sessions ended, not %d", sc.Organization().Slug(), got, want)
		}
	}
}

// sessionsEndedByRecovery is the count of sessions the recovery recorded in the Organization's ledger says ended.
func (w *world) sessionsEndedByRecovery(scope tenancy.Scope) int64 {
	w.t.Helper()
	for _, r := range w.ledger(scope) {
		if r.Kind != access.KindMemberRecovered {
			continue
		}
		var facts struct {
			Ended int64 `json:"sessions_ended"`
		}
		if err := json.Unmarshal(r.Facts, &facts); err != nil {
			w.t.Fatal(err)
		}
		return facts.Ended
	}
	w.t.Fatal("no recovery recorded")
	return 0
}

// Each person has their own recovery code: one person's new code voids none of another's, and wrong tries of one person's code
// slow that code only, never another holder's.
func TestRecoveryCodesArePerPersonAndWrongTriesSlowOnlyTheirOwn(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	issue := func(slug string) string {
		t.Helper()
		scope, b, _ := s.owner(slug, webauthntest.New(origin, "launchway.test"))
		_, me := s.memberMe(b)
		code, err := s.svc.IssuePersonRecoveryCode(t.Context(), scope.Organization().ID(), me.Member, access.RecoveryCompromisedPasskey, "a note")
		if err != nil {
			t.Fatal(err)
		}
		return code
	}
	beta, acme := issue("beta"), issue("acme")
	wrong := access.WrongSecretFor(acme)
	for i := range access.CodeTriesBurst + 2 {
		if r := s.do(newBrowser(fmt.Sprintf("198.51.100.%d", i+1)), "POST", "/v1/access/member/recovery/start", map[string]string{"code": wrong}); r.status == 200 {
			t.Fatalf("a wrong try was taken: %d", r.status)
		}
	}
	if r := s.do(newBrowser("203.0.113.1"), "POST", "/v1/access/member/recovery/start", map[string]string{"code": acme}); r.status == 200 {
		t.Errorf("the code tried wrong is not slowed: %d", r.status)
	}
	if r := s.do(newBrowser("203.0.113.2"), "POST", "/v1/access/member/recovery/start", map[string]string{"code": beta}); r.status != 200 {
		t.Errorf("another person's code: %d %s", r.status, r.body)
	}
	for _, e := range w.trail() {
		if bytes.Contains(e.Facts, []byte("a note")) {
			t.Errorf("the sealed note is in the trail: %s", e.Facts)
		}
	}
	for name, reason := range map[string]string{"a reason off the list": "lost the phone", "no reason": ""} {
		if _, err := s.svc.IssuePersonRecoveryCode(t.Context(), uuid.New(), uuid.New(), reason, ""); !errors.Is(err, access.ErrReason) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// recoveryNamesOnlyTheMemberThere checks the other Organization's ledger has the recovery once, about its own member, in the
// system's name, and nothing that names the person, the Organization the code was for or its member.
func (w *world) recoveryNamesOnlyTheMemberThere(scope tenancy.Scope, member, otherOrg, otherMember uuid.UUID) {
	w.t.Helper()
	n := 0
	for _, r := range w.ledger(scope) {
		if r.Kind != access.KindMemberRecovered {
			continue
		}
		n++
		raw, err := json.Marshal(r)
		if err != nil {
			w.t.Fatal(err)
		}
		if r.Target.ID != member || r.Actor.Kind != entry.ActorSystem || bytes.Contains(raw, []byte(otherOrg.String())) || bytes.Contains(raw, []byte(otherMember.String())) {
			w.t.Errorf("the recovery in the other Organization: %s", raw)
		}
	}
	if n != 1 {
		w.t.Errorf("%d recoveries recorded in the other Organization", n)
	}
}

// A member lists the sessions of their person, revokes another one, which the server then refuses, cannot revoke a session that is
// not the person's, and signs out.
func TestAMemberRevokesAnotherSessionAndSignsOut(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	s.run()
	w.tick(s)
	a := webauthntest.New(origin, "launchway.test")
	_, owner, p := s.owner("acme", a)
	other := newBrowser("192.0.2.110")
	if r := s.memberSignIn(other, "acme", a, p); r.status != 204 {
		t.Fatalf("a second session: %d %s", r.status, r.body)
	}
	var list access.SessionList
	if r := s.do(owner, "GET", "/v1/access/member/sessions", nil); json.Unmarshal(r.body, &list) != nil || len(list.Sessions) != 2 {
		t.Fatalf("the sessions: %d %s", r.status, r.body)
	}
	for _, x := range list.Sessions {
		if x.Current {
			continue
		}
		if r := s.do(owner, http.MethodDelete, "/v1/access/member/sessions/"+x.ID.String(), nil); r.status != 204 {
			t.Fatalf("revoke: %d %s", r.status, r.body)
		}
	}
	w.tick(s)
	if status, _ := s.memberMe(other); status != 401 {
		t.Errorf("a revoked session: %d", status)
	}
	if r := s.do(owner, http.MethodDelete, "/v1/access/member/sessions/"+uuid.NewString(), nil); r.status != 404 {
		t.Errorf("revoke a session that is not the person's: %d", r.status)
	}
	if r := s.do(owner, "POST", "/v1/access/member/sign-out", map[string]any{}); r.status != 204 {
		t.Errorf("sign out: %d %s", r.status, r.body)
	}
	if status, _ := s.memberMe(owner); status != 401 {
		t.Errorf("after the sign-out: %d", status)
	}
}

// addMemberPasskey registers a passkey of a new authenticator for the browser's member, after a step-up, and returns both.
func (s *server) addMemberPasskey(b *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey) (*webauthntest.Authenticator, *webauthntest.Passkey) {
	s.t.Helper()
	s.memberStepUp(b, a, p)
	start := s.do(b, "POST", "/v1/access/member/passkeys/start", map[string]any{})
	var st access.StartedCreation
	if err := json.Unmarshal(start.body, &st); err != nil || start.status != 200 {
		s.t.Fatalf("start a passkey: %d %s", start.status, start.body)
	}
	handle, err := base64.RawURLEncoding.DecodeString(st.Options.User.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	second := webauthntest.New(origin, "launchway.test")
	p2, reg, err := second.Register(st.Options.Challenge, handle)
	if err != nil {
		s.t.Fatal(err)
	}
	if r := s.do(b, "POST", "/v1/access/member/passkeys/finish", map[string]any{"ceremony": st.Ceremony, "credential": reg}); r.status != 204 {
		s.t.Fatalf("finish a passkey: %d %s", r.status, r.body)
	}
	return second, p2
}

// A member adds a passkey after a step-up and removes the first one, which then signs in no more while the new one does.
func TestAMemberAddsAPasskeyAndRemovesTheFirst(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, owner, p := s.owner("acme", a)
	second, p2 := s.addMemberPasskey(owner, a, p)
	if _, me := s.memberMe(owner); me.Passkeys != 2 {
		t.Errorf("%d passkeys", me.Passkeys)
	}
	var keys access.PasskeyList
	if r := s.do(owner, "GET", "/v1/access/member/passkeys", nil); json.Unmarshal(r.body, &keys) != nil || len(keys.Passkeys) != 2 {
		t.Fatalf("the passkeys: %d %s", r.status, r.body)
	}
	if r := s.do(owner, http.MethodDelete, "/v1/access/member/passkeys/"+keys.Passkeys[0].ID.String(), nil); r.status != 204 {
		t.Fatalf("remove the first: %d %s", r.status, r.body)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.111"), "acme", a, p); r.status != 401 {
		t.Errorf("a removed passkey: %d", r.status)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.112"), "acme", second, p2); r.status != 204 {
		t.Errorf("the new passkey: %d %s", r.status, r.body)
	}
}

// deleteOrganization deletes the Organization to its end.
func (w *world) deleteOrganization(org uuid.UUID) {
	w.t.Helper()
	if _, err := w.cell.BeginDeletion(w.t.Context(), org); err != nil {
		w.t.Fatal(err)
	}
	for done := false; !done; {
		var err error
		if done, err = wall.SweepBatches(w.t.Context(), w.cell, org, 100); err != nil {
			w.t.Fatal(err)
		}
	}
}

// A person who is a member of no Organization any more is removed, with their passkeys, sessions and codes, a day after their
// last membership went, and recorded in the installation's trail; a membership that arrives within the day keeps them.
func TestAPersonWithNoMembershipIsRemovedADayLater(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, me := s.memberMe(owner)
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	beta, gamma := s.org("beta"), s.org("gamma")
	for _, o := range []tenancy.Scope{beta, gamma} {
		if _, err = s.svc.JoinForTest(t.Context(), person, o.Organization().ID(), access.RoleViewer); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.svc.IssuePersonRecoveryCode(t.Context(), scope.Organization().ID(), me.Member, access.RecoveryOther, ""); err != nil {
		t.Fatal(err)
	}
	kept := func(after time.Duration, want bool) {
		t.Helper()
		w.clk.Advance(after)
		if rerr := s.svc.RemoveUnattached(t.Context()); rerr != nil {
			t.Fatal(rerr)
		}
		if found, ferr := s.svc.PersonExists(t.Context(), person); ferr != nil || found != want {
			t.Fatalf("%s on: kept %v, want %v (%v)", after, found, want, ferr)
		}
	}
	day := 24 * time.Hour
	w.deleteOrganization(scope.Organization().ID())
	w.deleteOrganization(beta.Organization().ID())
	kept(day+time.Hour, true)
	w.deleteOrganization(gamma.Organization().ID())
	kept(day-time.Hour, true)
	delta := s.org("delta")
	if _, err = s.svc.JoinForTest(t.Context(), person, delta.Organization().ID(), access.RoleViewer); err != nil {
		t.Fatal(err)
	}
	kept(2*time.Hour, true)
	w.deleteOrganization(delta.Organization().ID())
	kept(day-time.Minute, true)
	kept(time.Minute, false)
	removed := 0
	for _, e := range w.trail() {
		if e.Kind == access.KindPeopleRemoved {
			removed++
		}
	}
	if removed != 1 {
		t.Errorf("%d removals in the trail", removed)
	}
}

// A person's ceremony and an operator's have a cookie each: an operator's sign-in started in the same browser does not cancel a
// member's sign-in under way.
func TestAnOperatorsCeremonyDoesNotCancelAPersonsInTheSameBrowser(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, _, p := s.owner("acme", a)
	b := newBrowser("192.0.2.140")
	start := s.do(b, "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": "acme"})
	if start.status != 200 {
		t.Fatalf("start: %d %s", start.status, start.body)
	}
	if r := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{}); r.status != 200 {
		t.Fatalf("an operator's start: %d %s", r.status, r.body)
	}
	as, err := a.Assert(request(t, start), p)
	if err != nil {
		t.Fatal(err)
	}
	if r := s.do(b, "POST", "/v1/access/member/sign-in/finish", map[string]any{"credential": as}); r.status != 204 {
		t.Errorf("the member's sign-in after an operator's start: %d %s", r.status, r.body)
	}
}

// A member's sign-in whose assertion names another user handle than the passkey's person is refused, though its signature is
// sound: the handle is not signed, so it is checked against the person's.
func TestAMemberSignInWithAnotherUserHandleIsRefused(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, _, p := s.owner("acme", a)
	b := newBrowser("192.0.2.141")
	start := s.do(b, "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": "acme"})
	as, err := a.Assert(request(t, start), p)
	if err != nil {
		t.Fatal(err)
	}
	as.Response.UserHandle = base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))
	if r := s.do(b, "POST", "/v1/access/member/sign-in/finish", map[string]any{"credential": as}); r.status != 401 {
		t.Errorf("another user handle: %d %s", r.status, r.body)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.142"), "acme", a, p); r.status != 204 {
		t.Errorf("the passkey with its own handle: %d %s", r.status, r.body)
	}
}

// A person's session is bound to its Organization: a member of two Organizations, signed in to one, holds no right in the other,
// even with the member id of the other.
func TestTheAuthorizerHoldsASessionToItsOrganization(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, me := s.memberMe(owner)
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	beta := s.org("beta")
	there, err := s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	ask := func(bound tenancy.Scope) error {
		p := api.Principal{ID: there, Kind: entry.ActorPerson, Via: entry.ViaSession, TokenRef: uuid.New(), Organization: bound.Organization().ID().String(), AuthTime: w.clk.Now()}
		return s.svc.Authorize(t.Context(), api.AuthzRequest{Principal: p, OperationID: "listMembers", Method: "GET", Permission: "member.read", Organization: beta.Organization()})
	}
	if err = ask(beta); err != nil {
		t.Fatalf("a session bound to the Organization: %v", err)
	}
	if err = ask(scope); !errors.Is(err, api.ErrDenied) {
		t.Errorf("a session bound to another Organization: %v", err)
	}
}

// Two finishes of one invitation at the same time make one member: the other is refused.
func TestTwoFinishesOfOneInvitationAtOnceMakeOneMember(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	text := s.invite(scope)
	type started struct {
		b   *browser
		reg any
	}
	var two []started
	for i := range 2 {
		b := newBrowser(fmt.Sprintf("192.0.2.%d", 150+i))
		start := s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text})
		if start.status != 200 {
			t.Fatalf("start: %d %s", start.status, start.body)
		}
		challenge, handle := creation(t, start)
		_, reg, err := webauthntest.New(origin, "launchway.test").Register(challenge, handle)
		if err != nil {
			t.Fatal(err)
		}
		two = append(two, started{b: b, reg: reg})
	}
	statuses := make([]int, len(two))
	var wg sync.WaitGroup
	for i, st := range two {
		wg.Go(func() {
			statuses[i] = s.do(st.b, "POST", "/v1/access/invitations/finish", map[string]any{"credential": st.reg}).status
		})
	}
	wg.Wait()
	slices.Sort(statuses)
	if statuses[0] != 204 || statuses[1] != 401 {
		t.Errorf("the finishes: %v", statuses)
	}
	if n := s.svc.MembershipsOf(t.Context(), scope.Organization().ID()); n != 1 {
		t.Errorf("%d members", n)
	}
}

// Wrong tries count against the address they come from, never against the link: whoever knows an invitation's id cannot spoil it. The right
// secret spends no try, so that many people behind one address can join.
func TestWrongTriesOfAnInvitationSlowTheirAddressAndLeaveTheLink(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, member := s.inviteTo(owner, "Sam Example", "viewer")
	for _, text := range []string{s.invite(s.org("beta")), member} {
		wrong := access.WrongInvitationSecret(text)
		start := func(address, text string) int {
			return s.do(newBrowser(address), "POST", "/v1/access/invitations/start", map[string]string{"invitation": text}).status
		}
		for i := range 60 {
			if got := start(fmt.Sprintf("198.51.100.%d", i+1), wrong); got != 401 {
				t.Fatalf("a wrong try: %d", got)
			}
		}
		for i := range access.CodeTriesFree + 5 {
			if got := start("203.0.113.8", text); got != 200 {
				t.Fatalf("the right secret, time %d, after wrong tries from elsewhere: %d", i+1, got)
			}
		}
		for range access.CodeTriesFree {
			start("203.0.113.9", wrong)
		}
		if got := start("203.0.113.9", text); got != 401 {
			t.Errorf("an address that spent its tries: %d", got)
		}
		w.clk.Advance(access.CodeAddressEvery * access.CodeTriesFree)
	}
}

// An operator who accepts an invitation in a browser where they are signed in is named in the ledger's entry of the acceptance;
// an acceptance from a browser with no operator's session names none.
func TestAnOperatorWhoAcceptsAnInvitationThemselvesIsNamed(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.160")
	s.setup(b, webauthntest.New(origin, "launchway.test"))
	_, me := s.me(b)
	named := func(scope tenancy.Scope) []any {
		t.Helper()
		var out []any
		for _, r := range w.ledger(scope) {
			if r.Kind == access.KindInvitationAccepted {
				var facts map[string]any
				if err := json.Unmarshal(r.Facts, &facts); err != nil {
					t.Fatal(err)
				}
				out = append(out, facts["operator"])
			}
		}
		return out
	}
	acme, beta := s.org("acme"), s.org("beta")
	if p, r := s.accept(b, webauthntest.New(origin, "launchway.test"), s.invite(acme)); p == nil {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	if got := named(acme); len(got) != 1 || got[0] != me.Operator.String() {
		t.Errorf("an operator's acceptance names: %v", got)
	}
	if p, r := s.accept(newBrowser("192.0.2.161"), webauthntest.New(origin, "launchway.test"), s.invite(beta)); p == nil {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	if got := named(beta); len(got) != 1 || got[0] != nil {
		t.Errorf("an acceptance with no operator names: %v", got)
	}
}

// A session of one Organization that a sign-in to another replaces in the same browser ends, and the first Organization's ledger
// says so, through a notice in the transaction of the sign-in.
func TestASessionReplacedFromAnotherOrganizationIsRecordedInItsOwn(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	scope, b, p := s.owner("acme", a)
	_, me := s.memberMe(b)
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	beta := s.org("beta")
	if _, err = s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleViewer); err != nil {
		t.Fatal(err)
	}
	ended := func() int { return w.ledgerKinds(scope)[access.KindMemberSessionEnded] }
	before := ended()
	if r := s.memberSignIn(b, "beta", a, p); r.status != 204 {
		t.Fatalf("sign in to the other Organization: %d %s", r.status, r.body)
	}
	if err = s.svc.DeliverNotices(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := ended() - before; n != 1 {
		t.Errorf("%d ends recorded in the first Organization", n)
	}
}

// A member's sign-in is slowed address by address as a host code is: an address has CodeTriesFree refused finishes, then one
// each CodeAddressEvery, and a finish beyond them is refused even with the right passkey; another address is not slowed, and a
// sign-in that succeeds spends nothing, so many members behind one address still sign in.
func TestAMemberSignInIsSlowedAddressByAddress(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, _, p := s.owner("acme", a)
	stranger := webauthntest.New(origin, "launchway.test")
	_, _, q := s.owner("beta", stranger)
	for range access.CodeTriesFree + 2 {
		if r := s.memberSignIn(newBrowser("192.0.2.150"), "acme", a, p); r.status != 204 {
			t.Fatalf("a sign-in that succeeds spent a try: %d %s", r.status, r.body)
		}
	}
	for range access.CodeTriesFree {
		if r := s.memberSignIn(newBrowser("192.0.2.150"), "acme", stranger, q); r.status != 401 {
			t.Fatalf("a passkey of another Organization: %d %s", r.status, r.body)
		}
	}
	if r := s.memberSignIn(newBrowser("192.0.2.150"), "acme", a, p); r.status != 401 {
		t.Errorf("a finish beyond the address's tries was compared: %d %s", r.status, r.body)
	}
	if r := s.memberSignIn(newBrowser("192.0.2.151"), "acme", a, p); r.status != 204 {
		t.Errorf("another address: %d %s", r.status, r.body)
	}
	w.clk.Advance(access.CodeAddressEvery)
	if r := s.memberSignIn(newBrowser("192.0.2.150"), "acme", a, p); r.status != 204 {
		t.Errorf("a try that came back: %d %s", r.status, r.body)
	}
}

// A member's passkey that counts must count up: a sign-in moves the stored counter on, and an assertion whose counter went back,
// as a copied passkey's does, is refused.
func TestAMemberSignInNeedsAGrowingCounter(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	a.Counter = true
	_, _, p := s.owner("acme", a)
	for i := range 3 {
		if r := s.memberSignIn(newBrowser(fmt.Sprintf("192.0.2.%d", 160+i)), "acme", a, p); r.status != 204 {
			t.Fatalf("a sign-in with a counter that grew: %d %s", r.status, r.body)
		}
	}
	p.SetCount(2)
	a.Counter = false
	if r := s.memberSignIn(newBrowser("192.0.2.170"), "acme", a, p); r.status != 401 {
		t.Errorf("a counter that went back: %d", r.status)
	}
}

// A member lists the sessions of their person in their Organization, however many the person holds in another.
func TestAMemberSeesTheirSessionsWhateverTheyHoldElsewhere(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, p := s.owner("acme", a)
	_, me := s.memberMe(owner)
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	beta := s.org("beta")
	if _, err = s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleViewer); err != nil {
		t.Fatal(err)
	}
	for i := range 101 {
		w.clk.Advance(time.Second) // each newer than the one in acme
		if r := s.memberSignIn(newBrowser(fmt.Sprintf("198.51.100.%d", i+1)), "beta", a, p); r.status != 204 {
			t.Fatalf("a sign-in to beta: %d %s", r.status, r.body)
		}
	}
	var list struct {
		Sessions []access.SessionInfo `json:"sessions"`
	}
	if r := s.do(owner, "GET", "/v1/access/member/sessions", nil); r.status != 200 || json.Unmarshal(r.body, &list) != nil || len(list.Sessions) != 1 || !list.Sessions[0].Current {
		t.Errorf("the sessions in acme: %+v", list.Sessions)
	}
}

// addSSHKey registers a new key as the person's, after a step-up, and returns its fingerprint.
func addSSHKey(t *testing.T, s *server, who *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey) string {
	t.Helper()
	s.memberStepUp(who, a, p)
	line := newEd25519Line(t)
	if r := s.do(who, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": line}); r.status != 201 {
		t.Fatalf("add a key: %d %s", r.status, r.body)
	}
	key, _, _, _, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	return ssh.FingerprintSHA256(key)
}

// requireNoSSHKey fails the test when a key with the fingerprint still has an owner.
func requireNoSSHKey(t *testing.T, s *server, fingerprint string) {
	t.Helper()
	if _, err := s.svc.SSHKeyOwnerOf(t.Context(), fingerprint); !errors.Is(err, access.ErrSSHKeyUnknown) {
		t.Errorf("an SSH key survived the recovery: %v", err)
	}
}

func TestAMemberLearnsTheirOwnOrganizationsSlugAndNeverAnothers(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	acme, acmeOwner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	beta, betaOwner, _ := s.owner("beta", webauthntest.New(origin, "launchway.test"))

	got := s.do(acmeOwner, "GET", "/v1/access/member/me", nil)
	var me access.MemberMe
	if err := json.Unmarshal(got.body, &me); err != nil || got.status != 200 {
		t.Fatalf("acme me: %d %s %v", got.status, got.body, err)
	}
	if me.Organization.Slug != "acme" || me.Organization.ID != acme.Organization().ID() {
		t.Errorf("acme owner was told %+v", me)
	}
	if bytes.Contains(got.body, []byte("beta")) || bytes.Contains(got.body, []byte(beta.Organization().ID().String())) {
		t.Errorf("a session of acme learned of beta: %s", got.body)
	}
	_, other := s.memberMe(betaOwner)
	if other.Organization.Slug != "beta" || other.Organization.ID != beta.Organization().ID() {
		t.Errorf("beta owner was told %+v", other)
	}
	if bytes.Contains(s.do(betaOwner, "GET", "/v1/access/member/me", nil).body, []byte("acme")) {
		t.Error("a session of beta learned of acme")
	}
}
