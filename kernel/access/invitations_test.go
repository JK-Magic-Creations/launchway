package access_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const invitations = "/v1/organizations/acme/invitations"

// inviteTo invites a person from the browser and returns the invitation and the text its link carries.
func (s *server) inviteTo(b *browser, name, role string) (access.MemberInvitationJSON, string) {
	s.t.Helper()
	out := read[access.IssuedMemberInvitation](s.t, must(s.t, s.do(b, "POST", invitations, map[string]string{"name": name, "role": role}), http.StatusCreated))
	text, found := strings.CutPrefix(out.Link, origin+"/join#")
	if !found {
		s.t.Fatalf("the link is %q", out.Link)
	}
	return out.Invitation, text
}

// invited is a member who came by the Owner's invitation, in a browser of their own.
func (s *server) invited(owner *browser, name, role string) (*browser, *webauthntest.Authenticator, *webauthntest.Passkey, access.MemberMe) {
	s.t.Helper()
	_, text := s.inviteTo(owner, name, role)
	b, a := newBrowser("192.0.2.77"), webauthntest.New(origin, "launchway.test")
	p, r := s.accept(b, a, text)
	if p == nil {
		s.t.Fatalf("accept: %d %s", r.status, r.body)
	}
	_, me := s.memberMe(b)
	return b, a, p, me
}

func (s *server) openInvitations(b *browser) []access.MemberInvitationJSON {
	s.t.Helper()
	return read[access.MemberInvitationList](s.t, must(s.t, s.do(b, "GET", invitations, nil), http.StatusOK)).Invitations
}

// acceptHeld accepts the invitation in the browser with a passkey its person has already.
func (s *server) acceptHeld(b *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey, text string) reply {
	s.t.Helper()
	start := must(s.t, s.do(b, "POST", "/v1/access/invitations/passkey/start", map[string]string{"invitation": text}), http.StatusOK)
	as, err := a.Assert(request(s.t, start), p)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.do(b, "POST", "/v1/access/invitations/passkey/finish", map[string]any{"credential": as})
}

func TestAnOwnerInvitesAPersonWhoBecomesAMember(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, boss := s.memberMe(owner)

	inv, text := s.inviteTo(owner, " Sam Example ", "viewer")
	if inv.Name != "Sam Example" || inv.Role != "viewer" || inv.InvitedBy != boss.Member || inv.ExpiresAt.Sub(inv.CreatedAt) != access.InvitationLife {
		t.Errorf("invited %+v", inv)
	}
	listed := must(t, s.do(owner, "GET", invitations, nil), http.StatusOK)
	if strings.Contains(string(listed.body), text) || len(s.openInvitations(owner)) != 1 {
		t.Errorf("the list is %s", listed.body)
	}
	open := read[access.OpenInvitationJSON](t, must(t, s.do(newBrowser("192.0.2.70"), "POST", "/v1/access/invitations/read", map[string]string{"invitation": text}), http.StatusOK))
	if open.Organization != "acme" || open.Role != "viewer" || open.Name != "Sam Example" || len(open.Providers) != 0 {
		t.Errorf("the link says %+v", open)
	}
}

func TestWhoAcceptsAnInvitationIsAMemberWithItsRoleAndName(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, text := s.inviteTo(owner, "Sam Example", "viewer")
	b, a := newBrowser("192.0.2.71"), webauthntest.New(origin, "launchway.test")
	if p, r := s.accept(b, a, text); p == nil {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	if status, me := s.memberMe(b); status != http.StatusOK || me.Role != "viewer" || me.Name != "Sam Example" || me.Organization.Slug != "acme" {
		t.Errorf("signed in as %d %+v", status, me)
	}
	if left := s.openInvitations(owner); len(left) != 0 {
		t.Errorf("still open: %+v", left)
	}
	if p, _ := s.accept(newBrowser("192.0.2.72"), a, text); p != nil {
		t.Error("the link worked twice")
	}
	page := read[access.MemberPage](t, must(t, s.do(b, "GET", "/v1/organizations/acme/members", nil), http.StatusOK))
	if !slices.ContainsFunc(page.Items, func(m access.MemberJSON) bool { return m.Name == "Sam Example" && m.Origin == "invited" }) {
		t.Errorf("the members are %+v", page.Items)
	}
	for _, row := range w.ledger(scope) {
		if strings.Contains(string(mustJSON(t, row)), "Sam Example") {
			t.Errorf("the ledger names the member: %+v", row)
		}
	}
}

func TestOnlyAnOwnersPasskeyManagesInvitations(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, owner, key := s.owner("acme", a)
	viewer, va, vp, _ := s.invited(owner, "Sam Example", "viewer")
	inv, _ := s.inviteTo(owner, "Kim Example", "viewer")
	s.memberStepUp(viewer, va, vp)
	at := invitations + "/" + inv.ID.String()
	calls := map[string]func(b *browser) reply{
		"invite": func(b *browser) reply {
			return s.do(b, "POST", invitations, map[string]string{"name": "Lee", "role": "viewer"})
		},
		"reissue":  func(b *browser) reply { return s.do(b, "POST", at+"/reissue", map[string]any{}) },
		"withdraw": func(b *browser) reply { return s.do(b, "DELETE", at, nil) },
	}
	for name, call := range calls {
		if r := call(viewer); r.status < 400 {
			t.Errorf("a viewer may %s: %d", name, r.status)
		}
	}
	if r := s.do(viewer, "GET", invitations, nil); r.status < 400 {
		t.Errorf("a viewer lists the invitations: %d", r.status)
	}
	w.clk.Advance(6 * time.Minute)
	for name, call := range calls {
		if r := call(owner); r.code(t) != "step_up_required" {
			t.Errorf("%s with an old proof: %d %s", name, r.status, r.body)
		}
	}
	s.memberStepUp(owner, a, key)
	must(t, calls["withdraw"](owner), http.StatusNoContent)
}

func TestALinkThatEndedIsRefusedLikeAWrongOne(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	_, owner, key := s.owner("acme", a)
	gone, withdrawn := s.inviteTo(owner, "One", "viewer")
	must(t, s.do(owner, "DELETE", invitations+"/"+gone.ID.String(), nil), http.StatusNoContent)
	old, replaced := s.inviteTo(owner, "Two", "viewer")
	next := read[access.IssuedMemberInvitation](t, must(t, s.do(owner, "POST", invitations+"/"+old.ID.String()+"/reissue", map[string]any{}), http.StatusCreated))
	if next.Invitation.ID == old.ID || next.Invitation.Name != "Two" {
		t.Errorf("the new invitation is %+v", next.Invitation)
	}
	_, used := s.inviteTo(owner, "Three", "viewer")
	if p, r := s.accept(newBrowser("192.0.2.73"), webauthntest.New(origin, "launchway.test"), used); p == nil {
		t.Fatalf("accept: %d %s", r.status, r.body)
	}
	_, late := s.inviteTo(owner, "Four", "viewer")

	var answers []string
	refusedAs := func(what, text string) {
		t.Helper()
		for i, path := range []string{"/v1/access/invitations/read", "/v1/access/invitations/start", "/v1/access/invitations/passkey/start"} {
			r := s.do(newBrowser("198.51.100."+string(rune('1'+i))), "POST", path, map[string]string{"invitation": text})
			p := read[struct{ Code, Title, Detail string }](t, r)
			answers = append(answers, what+" "+path)
			if r.status != http.StatusUnauthorized || p.Code != "unauthenticated" {
				t.Errorf("%s at %s: %d %s", what, path, r.status, r.body)
			}
			w.clk.Advance(time.Minute)
		}
	}
	refusedAs("withdrawn", withdrawn)
	refusedAs("replaced", replaced)
	refusedAs("used", used)
	refusedAs("wrong", access.WrongInvitationSecret(late))
	w.clk.Advance(access.InvitationLife)
	refusedAs("ended", late)
	if len(answers) != 15 {
		t.Fatalf("%d answers", len(answers))
	}
	s.signInAgain(owner, a, key)
	if n := len(s.openInvitations(owner)); n != 2 {
		t.Errorf("%d invitations are listed, want the two that ran out", n)
	}
	w.clk.Advance(8 * 24 * time.Hour)
	s.signInAgain(owner, a, key)
	if n := len(s.openInvitations(owner)); n != 0 {
		t.Errorf("%d invitations are listed a week later", n)
	}
}

// signInAgain signs the browser in to acme again, after its session ran out.
func (s *server) signInAgain(b *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey) {
	s.t.Helper()
	must(s.t, s.memberSignIn(b, "acme", a, p), http.StatusNoContent)
}

func TestAnAcceptanceUnderWayEndsWithItsInvitation(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	for name, end := range map[string]func(id uuid.UUID){
		"withdrawn": func(id uuid.UUID) {
			must(t, s.do(owner, "DELETE", invitations+"/"+id.String(), nil), http.StatusNoContent)
		},
		"replaced": func(id uuid.UUID) {
			must(t, s.do(owner, "POST", invitations+"/"+id.String()+"/reissue", map[string]any{}), http.StatusCreated)
		},
	} {
		inv, text := s.inviteTo(owner, "Sam", "viewer")
		b, a := newBrowser("192.0.2.74"), webauthntest.New(origin, "launchway.test")
		challenge, handle := creation(t, must(t, s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text}), http.StatusOK))
		_, reg, err := a.Register(challenge, handle)
		if err != nil {
			t.Fatal(err)
		}
		end(inv.ID)
		if r := s.do(b, "POST", "/v1/access/invitations/finish", map[string]any{"credential": reg}); r.status != http.StatusUnauthorized {
			t.Errorf("%s: %d %s", name, r.status, r.body)
		}
	}
}

func TestAPersonInTwoOrganizationsStaysOnePerson(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	acme, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	a := webauthntest.New(origin, "launchway.test")
	beta, b, key := s.owner("beta", a)
	_, there := s.memberMe(b)

	_, text := s.inviteTo(owner, "Kim Example", "viewer")
	must(t, s.acceptHeld(b, a, key, text), http.StatusNoContent)
	_, here := s.memberMe(b)
	if here.Organization.Slug != "acme" || here.Role != "viewer" || here.Name != "Kim Example" || here.Member == there.Member || here.Passkeys != 1 {
		t.Errorf("in acme %+v, in beta %+v", here, there)
	}
	one, err := s.svc.PersonOf(t.Context(), acme.Organization().ID(), here.Member)
	if err != nil {
		t.Fatal(err)
	}
	two, err := s.svc.PersonOf(t.Context(), beta.Organization().ID(), there.Member)
	if err != nil || one != two {
		t.Errorf("persons %s and %s: %v", one, two, err)
	}

	_, again := s.inviteTo(owner, "Kim again", "viewer")
	if r := s.acceptHeld(b, a, key, again); r.code(t) != "conflict" {
		t.Errorf("a member joins twice: %d %s", r.status, r.body)
	}
	if n := len(s.openInvitations(owner)); n != 1 {
		t.Errorf("%d invitations are open: a refused acceptance used one", n)
	}
	must(t, s.memberSignIn(newBrowser("192.0.2.75"), "beta", a, key), http.StatusNoContent)
}

func TestAnInvitationIsAcceptedWithAnAccountAtAProvider(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	off := read[access.IdentityConnectionJSON](t, must(t, s.do(owner, "POST", connections, w.newConnection("Off ID")), http.StatusCreated))
	c := w.connect(s, owner, "Example ID")
	_, text := s.inviteTo(owner, "Sam Example", "viewer")
	b := newBrowser("192.0.2.76")
	open := read[access.OpenInvitationJSON](t, must(t, s.do(b, "POST", "/v1/access/invitations/read", map[string]string{"invitation": text}), http.StatusOK))
	if len(open.Providers) != 1 || open.Providers[0].Connection != c {
		t.Errorf("the providers are %+v", open.Providers)
	}
	const start = "/v1/access/invitations/provider/start"
	if r := s.do(b, "POST", start, map[string]string{"invitation": text, "connection": off.ID.String()}); r.status != http.StatusUnauthorized {
		t.Errorf("through a provider that is off: %d %s", r.status, r.body)
	}
	w.idp.SignInAs("sub-sam")
	must(t, s.finish(b, w.trip(s, b, start, map[string]string{"invitation": text, "connection": c.String(), "return_to": "/account"})), http.StatusOK)
	if _, me := s.memberMe(b); me.Role != "viewer" || me.Name != "Sam Example" || me.Passkeys != 0 {
		t.Errorf("signed in as %+v", me)
	}
}

func TestAProvidersWordInvitesNobody(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	w.idp.SignInAs("sub-alex")
	b := w.throughProvider(s, c, "192.0.2.78")
	needsPasskey(t, "invite", s.do(b, "POST", invitations, map[string]string{"name": "Sam", "role": "owner"}))
}

func TestAnInvitationEndsWhenItsMakerMayNotMakeIt(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	second, sa, sp, me := s.invited(owner, "Second Owner", "owner")
	s.memberStepUp(second, sa, sp)
	_, text := s.inviteTo(second, "Sam", "owner")
	must(t, s.do(owner, "PUT", "/v1/organizations/acme/members/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}), http.StatusNoContent)
	if p, _ := s.accept(newBrowser("192.0.2.79"), webauthntest.New(origin, "launchway.test"), text); p != nil {
		t.Error("an invitation outlived its maker's role")
	}
	if n := w.ledgerKinds(scope)[access.KindInvitationWithdrawn]; n != 1 {
		t.Errorf("%d ends recorded", n)
	}
}

func TestOneInvitationTakenTwiceAtOnceMakesOneMember(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	_, text := s.inviteTo(owner, "Sam", "viewer")
	type ready struct {
		b   *browser
		reg any
	}
	var both []ready
	for _, address := range []string{"192.0.2.80", "192.0.2.81"} {
		b, a := newBrowser(address), webauthntest.New(origin, "launchway.test")
		challenge, handle := creation(t, must(t, s.do(b, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text}), http.StatusOK))
		_, reg, err := a.Register(challenge, handle)
		if err != nil {
			t.Fatal(err)
		}
		both = append(both, ready{b, reg})
	}
	status := make([]int, len(both))
	var wg sync.WaitGroup
	for i, r := range both {
		wg.Go(func() {
			status[i] = s.do(r.b, "POST", "/v1/access/invitations/finish", map[string]any{"credential": r.reg}).status
		})
	}
	wg.Wait()
	slices.Sort(status)
	if !slices.Equal(status, []int{http.StatusNoContent, http.StatusUnauthorized}) || w.ledgerKinds(scope)[access.KindMemberCreated] != 2 {
		t.Errorf("answers %v, members made %d", status, w.ledgerKinds(scope)[access.KindMemberCreated])
	}
}

func TestAMemberChangesTheirOwnName(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	if _, me := s.memberMe(owner); me.Name != "" {
		t.Errorf("the first Owner starts as %q", me.Name)
	}
	const at = "/v1/access/member/name"
	must(t, s.do(owner, "PUT", at, map[string]string{"name": "Alex Müller"}), http.StatusNoContent)
	if _, me := s.memberMe(owner); me.Name != "Alex Müller" {
		t.Errorf("the name is %q", me.Name)
	}
	for _, bad := range []string{"   ", "two\nlines", "left\u202eright"} {
		if r := s.do(owner, "PUT", at, map[string]string{"name": bad}); r.status != http.StatusUnprocessableEntity {
			t.Errorf("%q: %d %s", bad, r.status, r.body)
		}
	}
	var rows []entry.Row
	for _, row := range w.ledger(scope) {
		if row.Kind == access.KindMemberRenamed {
			rows = append(rows, row)
		}
	}
	if len(rows) != 1 || strings.Contains(string(mustJSON(t, rows[0])), "Alex") {
		t.Errorf("recorded %+v", rows)
	}
}

func TestARetryOfAnInvitationIsAnsweredWithoutItsLink(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	call := func() access.IssuedMemberInvitation {
		t.Helper()
		return read[access.IssuedMemberInvitation](t, must(t, s.do(owner, "POST", invitations, map[string]string{"name": "Sam", "role": "viewer"}, "Idempotency-Key", "one-person-one-key"), http.StatusCreated))
	}
	first, again := call(), call()
	if first.Link == "" || again.Link != "" || again.Note == "" || again.Invitation.ID != first.Invitation.ID || len(s.openInvitations(owner)) != 1 {
		t.Errorf("first %+v, again %+v", first, again)
	}
	// What is kept for a retry outlives the invitation, so it holds no name.
	if first.Invitation.Name != "Sam" || again.Invitation.Name != "" {
		t.Errorf("the names: first %q, again %q", first.Invitation.Name, again.Invitation.Name)
	}
	anew := func() access.IssuedMemberInvitation {
		t.Helper()
		return read[access.IssuedMemberInvitation](t, must(t, s.do(owner, "POST", invitations+"/"+first.Invitation.ID.String()+"/reissue", map[string]any{}, "Idempotency-Key", "one-person-one-more-link"), http.StatusCreated))
	}
	if one, two := anew(), anew(); one.Invitation.Name != "Sam" || two.Invitation.Name != "" || two.Invitation.ID != one.Invitation.ID {
		t.Errorf("a new link: first %+v, again %+v", one, two)
	}
}

// sweepMembers runs the sweep of invitations that ran out and of former members' names once.
func (w *world) sweepMembers(scope tenancy.Scope) {
	w.t.Helper()
	units := worktest.Units{Module: "access", Recorder: w.rec, Checker: wall.Checker(w.t, w.cell)}
	if err := units.Do(w.t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		return access.SweepMembers(w.clk)(ctx, u, nil)
	}); err != nil {
		w.t.Fatal(err)
	}
}

func TestAnInvitationThatRanOutIsSweptAWeekLater(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, key := s.owner("acme", a)
	s.inviteTo(owner, "Sam", "viewer")
	w.clk.Advance(access.InvitationLife + 6*24*time.Hour)
	w.sweepMembers(scope)
	s.signInAgain(owner, a, key)
	if n := len(s.openInvitations(owner)); n != 1 {
		t.Errorf("%d invitations are left before the week is over", n)
	}
	w.clk.Advance(2 * 24 * time.Hour)
	w.sweepMembers(scope)
	w.sweepMembers(scope)
	if n := w.ledgerKinds(scope)[access.KindMembersSwept]; n != 1 {
		t.Errorf("%d sweeps recorded, want the one that removed something", n)
	}
}
