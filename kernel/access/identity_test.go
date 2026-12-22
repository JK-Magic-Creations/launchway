package access_test

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const connections = "/v1/organizations/acme/identity-connections"

// newProviderWorld is a world with a provider on this machine, which its servers allow by name.
func newProviderWorld(t *testing.T) (*world, *server) {
	t.Helper()
	return newProviderWorldOn(t, "")
}

// newProviderWorldOn is newProviderWorld on the database given (testlib.DatabaseURLAwaitingKernel); "" makes a fully migrated one.
func newProviderWorldOn(t *testing.T, database string) (*world, *server) {
	t.Helper()
	w := newWorldWith(t, wall.Pool{Database: database})
	p, err := idprovidertest.New(w.clk.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	u, err := url.Parse(p.Issuer)
	if err != nil {
		t.Fatal(err)
	}
	w.idp, w.idpHosts = p, []access.PrivateProvider{{Address: u.Host, Networks: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}}}
	return w, w.server()
}

func read[T any](t testing.TB, r reply) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(r.body, &out); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	return out
}

// must fails the test unless the answer has the status.
func must(t testing.TB, r reply, status int) reply {
	t.Helper()
	if r.status != status {
		t.Fatalf("%d %s, want %d", r.status, r.body, status)
	}
	return r
}

func (w *world) newConnection(name string) map[string]string {
	return map[string]string{"name": name, "issuer": w.idp.Issuer, "client_id": idprovidertest.ClientID, "client_secret": idprovidertest.ClientSecret}
}

// connect connects the world's provider in the Owner's browser and turns it on.
func (w *world) connect(s *server, owner *browser, name string) uuid.UUID {
	w.t.Helper()
	c := read[access.IdentityConnectionJSON](w.t, must(w.t, s.do(owner, "POST", connections, w.newConnection(name)), 201))
	on := read[access.IdentityConnectionJSON](w.t, must(w.t, s.do(owner, "PUT", connections+"/"+c.ID.String()+"/turn-on", map[string]any{}), 200))
	if c.State != "off" || on.State != "on" || on.CheckedAt == nil {
		w.t.Fatalf("connected %+v, turned on %+v", c, on)
	}
	return c.ID
}

// back is what a page sends when the browser comes back from the provider.
type back map[string]string

// trip starts a trip in the browser and visits the provider.
func (w *world) trip(s *server, b *browser, path string, body map[string]string) back {
	w.t.Helper()
	started := read[access.ProviderTripJSON](w.t, must(w.t, s.do(b, "POST", path, body), 200))
	got, ok := w.idp.Visit(started.Address)
	if !ok {
		w.t.Fatal("the provider refused the request")
	}
	rest, found := strings.CutPrefix(got.Address, origin+"/sign-in/return/")
	org, connection, both := strings.Cut(rest, "/")
	if !found || !both {
		w.t.Fatalf("the provider sent the browser to %s", got.Address)
	}
	out := back{"organization": org, "connection": connection, "state": got.State}
	for k, v := range map[string]string{"code": got.Code, "issuer": got.Issuer, "error": got.Error} {
		if v != "" {
			out[k] = v
		}
	}
	return out
}

func (w *world) signInTrip(s *server, b *browser, connection uuid.UUID) back {
	w.t.Helper()
	return w.trip(s, b, "/v1/access/member/sign-in/provider/start", map[string]string{"organization": "acme", "connection": connection.String(), "return_to": "/projects"})
}

func (s *server) finish(b *browser, in back) reply {
	s.t.Helper()
	return s.do(b, "POST", "/v1/access/member/provider/finish", in)
}

// link links the subject to the browser's member.
func (w *world) link(s *server, b *browser, connection uuid.UUID, subject string) reply {
	w.t.Helper()
	w.idp.SignInAs(subject)
	return s.finish(b, w.trip(s, b, "/v1/access/member/identities", map[string]string{"connection": connection.String(), "return_to": "/settings"}))
}

// linked is an Organization whose Owner connected the provider and linked sub-alex.
func (w *world) linked(s *server) (tenancy.Scope, *browser, uuid.UUID, *webauthntest.Authenticator, *webauthntest.Passkey) {
	w.t.Helper()
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, key := s.owner("acme", a)
	c := w.connect(s, owner, "Example ID")
	must(w.t, w.link(s, owner, c, "sub-alex"), 200)
	return scope, owner, c, a, key
}

// checkCookies fails the test for a cookie another site or a script could use, or a session's that outlives a provider's word.
func checkCookies(t *testing.T, cookies []*http.Cookie) {
	t.Helper()
	for _, c := range cookies {
		if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode || c.Name == access.PersonCookie && time.Duration(c.MaxAge)*time.Second > access.ProviderSessionLife {
			t.Errorf("cookie %+v", c)
		}
	}
}

func TestAMemberLinksAnAccountAndSignsInThroughIt(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, c, _, _ := w.linked(s)
	_, who := s.memberMe(owner)

	phone := newBrowser("192.0.2.20")
	shown := read[access.SignInProviderList](t, must(t, s.do(phone, "GET", "/v1/access/member/sign-in/providers?organization=acme", nil), 200))
	if len(shown.Providers) != 1 || shown.Providers[0].Connection != c || shown.Providers[0].Name != "Example ID" {
		t.Fatalf("the sign-in page shows %+v", shown)
	}
	in := w.signInTrip(s, phone, c)
	r := must(t, s.finish(phone, in), 200)
	if done := read[access.ProviderDoneJSON](t, r); done.Kind != "sign_in" || done.ReturnTo != "/projects" {
		t.Errorf("done %+v", done)
	}
	checkCookies(t, r.cookies)
	if status, me := s.memberMe(phone); status != 200 || me.Member != who.Member || !me.AuthenticatedAt.Equal(w.clk.Now().Truncate(time.Second)) {
		t.Errorf("signed in as %d %+v, the Owner is %s", status, me, who.Member)
	}
	mine := read[access.MemberIdentityList](t, must(t, s.do(phone, "GET", "/v1/access/member/identities", nil), 200))
	if len(mine.Identities) != 1 || mine.Identities[0].Connection != c {
		t.Errorf("the accounts of the member: %+v", mine)
	}
}

// Every step is in the ledger, and nothing that proves who someone is, or says who they are at the provider, is there or in a log.
func TestTheLedgerSaysWhatHappenedAndNotWhoAtTheProvider(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, _, c, _, _ := w.linked(s)
	b := newBrowser("192.0.2.20")
	in := w.signInTrip(s, b, c)
	must(t, s.finish(b, in), 200)
	kinds := w.ledgerKinds(scope)
	if kinds[access.KindConnectionMade] != 1 || kinds[access.KindConnectionOn] != 1 || kinds[access.KindIdentityLinked] != 1 || kinds[access.KindIdentitySignedIn] != 1 {
		t.Errorf("the ledger holds %v", kinds)
	}
	entries, err := json.Marshal(w.ledger(scope))
	if err != nil {
		t.Fatal(err)
	}
	for what, text := range map[string]string{"code": in["code"], "state": in["state"], "secret": idprovidertest.ClientSecret, "subject": "sub-alex", "address": "alex@example.com", "group": "example-admins"} {
		if strings.Contains(w.logs.String(), text) || strings.Contains(string(entries), text) {
			t.Errorf("the %s is in the logs or the ledger", what)
		}
	}
}

// What a provider says of a person is nowhere in the database in the clear, their address and groups included, and the subject and the
// client secret are only in sealed columns: the whole database is searched when the test has ended.
func TestTheDatabaseHoldsNoAccountInTheClear(t *testing.T) {
	w, s := newProviderWorld(t)
	testlib.Guard(t, w.url, "subject-of-alex", "alex@example.com", "example-admins", idprovidertest.ClientSecret)
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	c := w.connect(s, owner, "Example ID")
	must(t, w.link(s, owner, c, "subject-of-alex"), 200)
	b := newBrowser("192.0.2.20")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
	w.signInTrip(s, b, c)
}

func TestATripIsEndedOnceByTheBrowserThatStartedIt(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	other := s.org("other")
	mine, theirs := newBrowser("192.0.2.21"), newBrowser("192.0.2.22")
	in := w.signInTrip(s, mine, c)
	must(t, s.finish(newBrowser("192.0.2.23"), in), 401) // no cookie
	w.signInTrip(s, theirs, c)
	must(t, s.finish(theirs, in), 401) // the cookie of another trip
	for field, id := range map[string]string{"organization": other.Organization().ID().String(), "connection": uuid.NewString()} {
		elsewhere := maps.Clone(in)
		elsewhere[field] = id
		must(t, s.finish(mine, elsewhere), 401) // the page of another Organization, and of another connection
	}
	held := mine.cookies[access.ProviderCookie]
	must(t, s.finish(mine, in), 200) // none of them used it up
	again := newBrowser("192.0.2.24")
	again.cookies[access.ProviderCookie] = held
	n := w.idp.Requests("token")
	must(t, s.finish(again, in), 401) // the same trip again
	if w.idp.Requests("token") != n {
		t.Error("a used trip asked the provider")
	}
	late := w.signInTrip(s, again, c)
	w.clk.Advance(access.CeremonyLife)
	must(t, s.finish(again, late), 401)
	if w.idp.Requests("token") != n {
		t.Error("a trip that is too late asked the provider")
	}
	if len(again.cookies[access.PersonCookie]) != 0 {
		t.Error("a refused trip started a session")
	}
}

// A code of another trip is no use in this one: the provider refuses it for its PKCE challenge, and the trip is used.
func TestACodeOfAnotherTripSignsNobodyIn(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	victim, thief := newBrowser("192.0.2.25"), newBrowser("192.0.2.26")
	stolen := w.signInTrip(s, victim, c)
	w.idp.SignInAs("sub-thief")
	in := w.signInTrip(s, thief, c)
	in["code"] = stolen["code"]
	must(t, s.finish(thief, in), 401)
	if thief.cookies[access.PersonCookie] != "" {
		t.Error("the thief is signed in")
	}
}

func TestAProviderThatMisbehavesSignsNobodyIn(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	for i, f := range []idprovidertest.Fault{
		idprovidertest.WrongNonce, idprovidertest.WrongAudience, idprovidertest.WrongIssuer, idprovidertest.Expired, idprovidertest.NotSigned,
		idprovidertest.SignedWithTheSecret, idprovidertest.SignedWithAnotherKey, idprovidertest.Deny, idprovidertest.WrongAnswerIssuer, idprovidertest.NoIDToken,
	} {
		b := newBrowser(netip.AddrFrom4([4]byte{198, 51, 100, byte(i + 1)}).String())
		before := w.kinds()[access.KindSignInRefused]
		w.idp.Break(f)
		r := s.finish(b, w.signInTrip(s, b, c))
		if r.status != 401 || b.cookies[access.PersonCookie] != "" {
			t.Errorf("%s: %d %s", f, r.status, r.body)
		}
		if i < 5 && w.kinds()[access.KindSignInRefused] != before+1 {
			t.Errorf("%s: the refusal is not in the trail", f)
		}
	}
}

// Someone the provider knows and Launchway does not is refused, though their address is a member's: nothing but the subject is looked at.
func TestAnAccountNobodyLinkedIsRefusedAndMakesNobody(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, c, _, _ := w.linked(s)
	w.idp.SignInAs("sub-robin")
	b := newBrowser("192.0.2.27")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 401)
	page := read[access.MemberPage](t, must(t, s.do(owner, "GET", "/v1/organizations/acme/members", nil), 200))
	if len(page.Items) != 1 {
		t.Errorf("%d members", len(page.Items))
	}
}

func TestRefusedReturnsSlowTheirAddress(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	b := newBrowser("192.0.2.28")
	in := w.signInTrip(s, b, c)
	for range access.CodeTriesFree {
		must(t, s.finish(newBrowser(b.address), in), 401)
	}
	must(t, s.finish(b, in), 401)
	w.clk.Advance(access.CodeAddressEvery)
	must(t, s.finish(b, in), 200) // the one beyond the limit was not looked at, so the trip is not used
}

func TestAProviderThatIsDownStopsNoPasskey(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, a, key := w.linked(s)
	w.clk.Advance(11 * time.Minute) // the document read before is not kept so long
	b := newBrowser("192.0.2.29")
	w.idp.Break(idprovidertest.Down)
	start := map[string]string{"organization": "acme", "connection": c.String()}
	if r := s.do(b, "POST", "/v1/access/member/sign-in/provider/start", start); r.status != 503 || !strings.Contains(string(r.body), "passkey") {
		t.Errorf("a provider that is down: %d %s", r.status, r.body)
	}
	w.idp.Break(idprovidertest.None)
	w.clk.Advance(5 * time.Second) // it is remembered that long that the provider was down
	for range access.CodeTriesFree + 1 {
		in := w.signInTrip(s, b, c)
		w.idp.Break(idprovidertest.RedirectedToken)
		must(t, s.finish(b, in), 503)
		w.idp.Break(idprovidertest.None)
	}
	must(t, s.memberSignIn(b, "acme", a, key), 204)
}

func TestASessionThroughAProviderEndsAfterEightHours(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, a, key := w.linked(s)
	b := newBrowser("192.0.2.30")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
	for range 15 {
		w.clk.Advance(30 * time.Minute)
		if status, _ := s.memberMe(b); status != 200 {
			t.Fatal("the session ended early")
		}
	}
	// A passkey proves who the person is, and gives the session no longer life.
	s.memberStepUp(b, a, key)
	if status, _ := s.memberMe(b); status != 200 {
		t.Fatal("the step-up ended the session")
	}
	w.clk.Advance(30 * time.Minute)
	if status, _ := s.memberMe(b); status != 401 {
		t.Errorf("after eight hours: %d", status)
	}
}

func TestTurningAConnectionOffEndsItsSessionsOnEveryServer(t *testing.T) {
	w, s := newProviderWorld(t)
	second := w.server()
	s.run()
	second.run()
	w.tick(s, second)
	_, owner, c, a, key := w.linked(s)
	b, stepped := newBrowser("192.0.2.31"), newBrowser("192.0.2.32")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
	must(t, s.finish(stepped, w.signInTrip(s, stepped, c)), 200)
	s.memberStepUp(stepped, a, key)
	for _, on := range []*server{s, second} {
		if status, _ := on.memberMe(b); status != 200 {
			t.Fatalf("before: %d", status)
		}
	}
	waiting := newBrowser("192.0.2.33")
	in := w.signInTrip(s, waiting, c)
	must(t, s.do(owner, "PUT", connections+"/"+c.String()+"/turn-off", map[string]any{}), 204)
	w.tick(s, second)
	w.tick(s, second)
	for _, on := range []*server{s, second} {
		if status, _ := on.memberMe(b); status != 401 {
			t.Errorf("a session through the connection: %d", status)
		}
		if status, _ := on.memberMe(stepped); status != 401 {
			t.Errorf("a session through the connection, stepped up with a passkey: %d", status)
		}
		if status, _ := on.memberMe(owner); status != 200 {
			t.Errorf("a session of a passkey: %d", status)
		}
	}
	must(t, s.finish(waiting, in), 401)
	must(t, s.do(waiting, "POST", "/v1/access/member/sign-in/provider/start", map[string]string{"organization": "acme", "connection": c.String()}), 401)
	if shown := read[access.SignInProviderList](t, s.do(waiting, "GET", "/v1/access/member/sign-in/providers?organization=acme", nil)); len(shown.Providers) != 0 {
		t.Errorf("the sign-in page shows %+v", shown)
	}
	must(t, s.do(owner, "PUT", connections+"/"+c.String()+"/turn-on", map[string]any{}), 200)
	must(t, s.finish(waiting, w.signInTrip(s, waiting, c)), 200) // the link was kept
}

// connectWithout connects the world's provider and turns it on with no browser: for an Owner who has no passkey to do it with.
func (w *world) connectWithout(s *server, scope tenancy.Scope, name string) access.IdentityConnection {
	w.t.Helper()
	ctx := asOperator(w.t)
	var c access.IdentityConnection
	err := wall.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		c, err = s.svc.AddIdentityConnection(ctx, tx, scope, uuid.New(), access.NewIdentityConnection{Name: name, Issuer: w.idp.Issuer, ClientID: idprovidertest.ClientID, ClientSecret: idprovidertest.ClientSecret})
		return err
	})
	if err == nil {
		c, err = s.svc.TurnOnIdentityConnection(ctx, scope.Organization().ID(), c, func(context.Context, tenancy.Tx) error { return nil })
	}
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// acceptByProvider makes the first Owner of a new Organization, acme, whose only way in is an account at the provider: the acceptance is
// tested below the API, where an Organization with no member can have a connection.
func (w *world) acceptByProvider(s *server, subject string) (tenancy.Scope, *browser, uuid.UUID) {
	w.t.Helper()
	scope := s.org("acme")
	c := w.connectWithout(s, scope, "Example ID")
	link := s.invite(scope)
	b := newBrowser("192.0.2.34")
	started, err := s.svc.StartProviderAcceptance(w.t.Context(), b.address, link, c.ID, "/")
	if err != nil {
		w.t.Fatal(err)
	}
	b.cookies[access.ProviderCookie] = started.Cookie
	w.idp.SignInAs(subject)
	got, ok := w.idp.Visit(started.Address)
	if !ok {
		w.t.Fatal("the provider refused the request")
	}
	in := back{"organization": scope.Organization().ID().String(), "connection": c.ID.String(), "state": got.State, "code": got.Code, "issuer": got.Issuer}
	if done := read[access.ProviderDoneJSON](w.t, must(w.t, s.finish(b, in), 200)); done.Kind != "accept" {
		w.t.Fatalf("done %+v", done)
	}
	if _, err = s.svc.StartProviderAcceptance(w.t.Context(), b.address, link, c.ID, "/"); err == nil {
		w.t.Error("the invitation was accepted and can be again")
	}
	return scope, b, c.ID
}

func TestAnInvitationIsAcceptedWithAnAccount(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, b, c := w.acceptByProvider(s, "sub-sam")
	status, me := s.memberMe(b)
	if status != 200 || me.Role != "owner" || me.Passkeys != 0 {
		t.Fatalf("%d %+v", status, me)
	}
	if n := w.ledgerKinds(scope)[access.KindInvitationAccepted]; n != 1 {
		t.Errorf("%d acceptances recorded", n)
	}
	again := newBrowser("192.0.2.35")
	must(t, s.finish(again, w.signInTrip(s, again, c)), 200)
	if _, other := s.memberMe(again); other.Member != me.Member {
		t.Errorf("signed in as %s, accepted as %s", other.Member, me.Member)
	}
}

func TestTheLastWayInIsNeverRemoved(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c := w.acceptByProvider(s, "sub-sam")
	_, me := s.memberMe(owner)
	link := read[access.MemberIdentityList](t, s.do(owner, "GET", "/v1/access/member/identities", nil)).Identities[0].ID.String()
	refused := func(when string) {
		t.Helper()
		for what, r := range map[string]reply{
			"turn off": s.do(owner, "PUT", connections+"/"+c.String()+"/turn-off", map[string]any{}),
			"remove":   s.do(owner, "DELETE", connections+"/"+c.String(), nil),
			"unlink":   s.do(owner, "DELETE", "/v1/access/member/identities/"+link, nil),
		} {
			if r.status != 409 || r.code(t) != "conflict" {
				t.Errorf("%s, %s: %d %s", when, what, r.status, r.body)
			}
		}
	}
	refused("one account, no passkey")
	// An Owner whom nothing lets in is no way in for the Organization, and a role given up cannot leave only them.
	locked := newBrowser("192.0.2.36")
	locked.cookies[access.PersonCookie] = w.addMember(s, scope, "owner")
	refused("another Owner with no way in")
	if r := s.do(locked, "PUT", "/v1/organizations/acme/members/"+me.Member.String()+"/role", map[string]string{"role": "viewer"}); r.status != 409 {
		t.Errorf("the only Owner who can sign in gives up the role: %d %s", r.status, r.body)
	}
	if status, _ := s.memberMe(owner); status != 200 {
		t.Fatalf("a refused change ended the session: %d", status)
	}
	a := webauthntest.New(origin, "launchway.test")
	start := read[access.StartedCreation](t, must(t, s.do(owner, "POST", "/v1/access/member/passkeys/start", map[string]any{}), 200))
	_, handle := creation(t, reply{status: 200, body: mustJSON(t, start.Options)})
	key, reg, err := a.Register(start.Options.Challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.do(owner, "POST", "/v1/access/member/passkeys/finish", map[string]any{"ceremony": start.Ceremony, "credential": reg}), 204)
	must(t, s.do(owner, "DELETE", "/v1/access/member/identities/"+link, nil), 204)
	if status, _ := s.memberMe(owner); status != 401 {
		t.Errorf("the session through the account outlived its link: %d", status)
	}
	must(t, s.memberSignIn(owner, "acme", a, key), 204)
	keys := read[access.PasskeyList](t, s.do(owner, "GET", "/v1/access/member/passkeys", nil))
	must(t, w.link(s, owner, c, "sub-sam"), 200)
	if r := s.do(owner, "DELETE", "/v1/access/member/passkeys/"+keys.Passkeys[0].ID.String(), nil); r.status != 409 {
		t.Errorf("the last passkey, with an account linked: %d", r.status)
	}
	must(t, s.do(owner, "DELETE", connections+"/"+c.String(), nil), 204)
}

// An Owner with an account at each of two providers, and no passkey, keeps one of them however the two are turned off.
func TestTwoConnectionsTurnedOffAtOnceLeaveOne(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, first := w.acceptByProvider(s, "sub-sam")
	second := w.connectWithout(s, scope, "Second").ID
	must(t, w.link(s, owner, second, "sub-sam"), 200)
	got := make([]int, 2)
	var both sync.WaitGroup
	for i, c := range []uuid.UUID{first, second} {
		b := newBrowser(owner.address)
		b.cookies[access.PersonCookie] = owner.cookies[access.PersonCookie]
		both.Go(func() { got[i] = s.do(b, "PUT", connections+"/"+c.String()+"/turn-off", map[string]any{}).status })
	}
	both.Wait()
	list := read[access.SignInProviderList](t, s.do(owner, "GET", "/v1/access/member/sign-in/providers?organization=acme", nil))
	if len(list.Providers) != 1 {
		t.Errorf("answers %v left %d providers on", got, len(list.Providers))
	}
}

func TestAProviderProvesWhoSomeoneIsAgainOnlyIfItSaysWhen(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, _, _ := w.linked(s)
	b := newBrowser("192.0.2.37")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
	_, first := s.memberMe(b)
	w.clk.Advance(20 * time.Minute)
	if r := s.do(b, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "tool", "role": "viewer"}); r.code(t) != "step_up_required" {
		t.Fatalf("a decision with an old proof: %d %s", r.status, r.body)
	}
	up := func() back {
		return w.trip(s, b, "/v1/access/member/step-up/provider/start", map[string]string{"connection": c.String(), "return_to": "/settings"})
	}
	for _, f := range []idprovidertest.Fault{idprovidertest.NoAuthTime, idprovidertest.OldAuthTime} {
		w.idp.Break(f)
		if r := s.finish(b, up()); r.status != 422 || !strings.Contains(string(r.body), "auth_time") {
			t.Errorf("%s: %d %s", f, r.status, r.body)
		}
	}
	w.idp.Break(idprovidertest.None)
	w.idp.SignInAs("sub-robin")
	must(t, s.finish(b, up()), 401) // an account that is not the caller's
	w.idp.SignInAs("sub-alex")
	if status, me := s.memberMe(b); status != 200 || me.Session != first.Session {
		t.Fatalf("a refused proof changed the session: %d", status)
	}
	in := up()
	if ask := w.idp.LastAsk(); ask.Get("max_age") != "0" || ask.Get("prompt") != "login" {
		t.Errorf("asked %v", ask)
	}
	must(t, s.finish(b, in), 200)
	if status, me := s.memberMe(b); status != 200 || me.Session == first.Session || !me.AuthenticatedAt.After(first.AuthenticatedAt) {
		t.Errorf("%d %+v", status, me)
	}
	s.token(b, "/v1/organizations/acme/tokens")
	if n := w.ledgerKinds(scope)[access.KindMemberSteppedUp]; n != 1 {
		t.Errorf("%d proofs recorded", n)
	}
	if status, _ := s.memberMe(owner); status != 200 {
		t.Errorf("another session of the member: %d", status)
	}
}

// A sign-in at a provider that does not say when the person proved who they are, or says that it was a while ago, is no recent proof.
func TestASignInWithNoRecentProofIsNotRecent(t *testing.T) {
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	for i, f := range []idprovidertest.Fault{idprovidertest.NoAuthTime, idprovidertest.OldAuthTime} {
		b := newBrowser(netip.AddrFrom4([4]byte{198, 51, 100, byte(i + 50)}).String())
		w.idp.Break(f)
		must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
		if r := s.do(b, "POST", "/v1/access/member/identities", map[string]string{"connection": c.String()}); r.code(t) != "step_up_required" {
			t.Errorf("%s: %d %s", f, r.status, r.body)
		}
	}
}

func TestALinkNeedsALiveSessionAndAnAccountOfItsOwn(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, _, _ := w.linked(s)
	other := newBrowser("192.0.2.38")
	other.cookies[access.PersonCookie] = w.addMember(s, scope, "viewer")
	must(t, w.link(s, other, c, "sub-alex"), 409)  // the Owner's account
	must(t, w.link(s, owner, c, "sub-robin"), 409) // a second account of the Owner's
	w.idp.SignInAs("sub-robin")
	in := w.trip(s, other, "/v1/access/member/identities", map[string]string{"connection": c.String()})
	must(t, s.do(other, "POST", "/v1/access/member/sign-out", map[string]any{}), 204)
	must(t, s.finish(other, in), 401)
	must(t, s.do(newBrowser("192.0.2.39"), "POST", "/v1/access/member/identities", map[string]string{"connection": c.String()}), 401)
}

func TestARecoveryUnlinksEveryAccount(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, a, _ := w.linked(s)
	_, me := s.memberMe(owner)
	code, err := s.svc.IssuePersonRecoveryCode(t.Context(), scope.Organization().ID(), me.Member, access.RecoveryCompromisedPasskey, "")
	if err != nil {
		t.Fatal(err)
	}
	b := newBrowser("192.0.2.40")
	challenge, handle := creation(t, must(t, s.do(b, "POST", "/v1/access/member/recovery/start", map[string]string{"code": code}), 200))
	_, reg, err := a.Register(challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.do(b, "POST", "/v1/access/member/recovery/finish", map[string]any{"credential": reg}), 204)
	thief := newBrowser("192.0.2.41")
	must(t, s.finish(thief, w.signInTrip(s, thief, c)), 401)
	if n := w.ledgerKinds(scope)[access.KindIdentityUnlinked]; n != 1 {
		t.Errorf("%d links recorded as removed", n)
	}
	must(t, w.link(s, b, c, "sub-alex"), 200)
}

// A link another Organization holds is out of a recovery's reach, so its age is judged at the sign-in.
func TestALinkOlderThanARecoverySignsNobodyIn(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, _, _ := w.linked(s)
	_, me := s.memberMe(owner)
	if err := s.svc.MarkRecoveredForTest(t.Context(), scope.Organization().ID(), me.Member); err != nil {
		t.Fatal(err)
	}
	b := newBrowser("192.0.2.42")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 401)
}

func TestOnlyAnOwnersSessionManagesConnections(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, _, _ := w.linked(s)
	viewer := newBrowser("192.0.2.43")
	viewer.cookies[access.PersonCookie] = w.addMember(s, scope, "viewer")
	at := connections + "/" + c.String()
	for _, r := range []reply{
		s.do(viewer, "GET", connections, nil), s.do(viewer, "POST", connections, w.newConnection("Mine")), s.do(viewer, "PUT", at+"/turn-off", map[string]any{}),
		s.do(viewer, "DELETE", at, nil), s.do(viewer, "PUT", at+"/credentials", map[string]string{"client_id": "x", "client_secret": "y"}),
	} {
		if r.status != 404 {
			t.Errorf("a viewer: %d %s", r.status, r.body)
		}
	}
	made := must(t, s.do(owner, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "reader", "role": "owner", "expires_in_days": 1}), 201)
	token := read[struct {
		Token string `json:"token"`
	}](t, made).Token
	program, bearer := newBrowser("192.0.2.44"), "Bearer "+token
	listed := must(t, s.do(program, "GET", connections, nil, "Authorization", bearer), 200)
	if strings.Contains(string(listed.body), idprovidertest.ClientSecret) || !strings.Contains(string(listed.body), origin+"/sign-in/return/"+scope.Organization().ID().String()+"/"+c.String()) {
		t.Errorf("listed %s", listed.body)
	}
	for _, r := range []reply{
		s.do(program, "POST", connections, w.newConnection("Mine"), "Authorization", bearer), s.do(program, "DELETE", at, nil, "Authorization", bearer),
		s.do(program, "PUT", at+"/turn-off", map[string]any{}, "Authorization", bearer),
	} {
		if r.status != 403 || r.code(t) != "sign_in_required" {
			t.Errorf("a program: %d %s", r.status, r.body)
		}
	}
}

// No answer about a connection says anything of its client secret: its fields are the ones listed here, none of which is about the
// secret (so not its length either), and no answer, a refusal included, holds as much as six characters of it in a row.
func TestNoAnswerAboutAConnectionSaysAnythingOfItsSecret(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	const first, second = "Qz7-first-hidden-value-Kp4", "Wx9-second-hidden-value-Jm2"
	add := w.newConnection("Example ID")
	add["client_secret"] = first
	made := must(t, s.do(owner, "POST", connections, add), 201)
	at := connections + "/" + read[access.IdentityConnectionJSON](t, made).ID.String()
	answers := map[string]reply{
		"add": made, "add a name again": must(t, s.do(owner, "POST", connections, add), 409),
		"replace":           must(t, s.do(owner, "PUT", at+"/credentials", map[string]string{"client_id": "launchway", "client_secret": second}), 204),
		"replace, refused":  must(t, s.do(owner, "PUT", at+"/credentials", map[string]string{"client_id": "a\nb", "client_secret": second}), 422),
		"list":              must(t, s.do(owner, "GET", connections, nil), 200),
		"turn on":           must(t, s.do(owner, "PUT", at+"/turn-on", map[string]any{}), 200),
		"sign-in providers": must(t, s.do(owner, "GET", "/v1/access/member/sign-in/providers?organization=acme", nil), 200),
		"turn off":          must(t, s.do(owner, "PUT", at+"/turn-off", map[string]any{}), 204),
	}
	for what, r := range answers {
		for _, secret := range []string{first, second} {
			for i := range len(secret) - 5 {
				if strings.Contains(string(r.body), secret[i:i+6]) {
					t.Errorf("%s answers with %q of the secret: %s", what, secret[i:i+6], r.body)
				}
			}
		}
	}
	listed := read[struct {
		Connections []map[string]any `json:"connections"`
	}](t, answers["list"]).Connections
	if len(listed) != 1 {
		t.Fatalf("listed %v", listed)
	}
	for what, c := range map[string]map[string]any{"add": read[map[string]any](t, made), "list": listed[0], "turn on": read[map[string]any](t, answers["turn on"])} {
		for field := range c {
			if !slices.Contains([]string{"id", "name", "issuer", "client_id", "return_address", "state", "created_at", "checked_at"}, field) {
				t.Errorf("%s answers with the field %q", what, field)
			}
		}
	}
}

func TestAConnectionThatCannotWorkIsRefusedInWords(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, c, _, _ := w.linked(s)
	for field, bad := range map[string]string{"issuer": "http://id.example.com/", "name": " ", "client_id": "a\nb", "client_secret": " x"} {
		in := w.newConnection("Another")
		in[field] = bad
		if r := s.do(owner, "POST", connections, in); r.status != 422 {
			t.Errorf("%s %q: %d %s", field, bad, r.status, r.body)
		}
	}
	must(t, s.do(owner, "POST", connections, w.newConnection("Example ID")), 409)
	at := connections + "/" + read[access.IdentityConnectionJSON](t, must(t, s.do(owner, "POST", connections, w.newConnection("Another")), 201)).ID.String()
	w.idp.Break(idprovidertest.OnlySharedKeys)
	if r := s.do(owner, "PUT", at+"/turn-on", map[string]any{}); r.status != 422 || !strings.Contains(string(r.body), "signing key") {
		t.Errorf("a provider that signs with the secret: %d %s", r.status, r.body)
	}
	w.idp.Break(idprovidertest.None)
	w.clk.Advance(5 * time.Second) // it is remembered that long that the provider cannot be used
	must(t, s.do(newBrowser("192.0.2.45"), "POST", "/v1/access/member/sign-in/provider/start", map[string]string{"organization": "acme", "connection": strings.TrimPrefix(at, connections+"/")}), 401)

	// New credentials are used by the next sign-in.
	change := func(secret string) {
		must(t, s.do(owner, "PUT", connections+"/"+c.String()+"/credentials", map[string]string{"client_id": idprovidertest.ClientID, "client_secret": secret}), 204)
	}
	b := newBrowser("192.0.2.46")
	change("another")
	must(t, s.finish(b, w.signInTrip(s, b, c)), 401)
	change(idprovidertest.ClientSecret)
	must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
	for range access.MaxIdentityConnections - 2 {
		must(t, s.do(owner, "POST", connections, w.newConnection("N"+uuid.NewString()[:8])), 201)
	}
	must(t, s.do(owner, "POST", connections, w.newConnection("One too many")), 422)
}

func TestAProviderInsideTheNetworkNeedsTheOperator(t *testing.T) {
	w, _ := newProviderWorld(t)
	w.idpHosts = nil
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	c := read[access.IdentityConnectionJSON](t, must(t, s.do(owner, "POST", connections, w.newConnection("Inside")), 201))
	if r := s.do(owner, "PUT", connections+"/"+c.ID.String()+"/turn-on", map[string]any{}); r.status != 422 || !strings.Contains(string(r.body), "operator") {
		t.Errorf("%d %s", r.status, r.body)
	}
	if n := w.idp.Requests("discovery"); n != 0 {
		t.Errorf("%d requests reached the provider", n)
	}
}

func TestATripComesBackOnlyToAPageOfThisInstallation(t *testing.T) {
	for _, good := range []string{"/", "/projects", "/projects/x_1/runs?tab=log&page=2#line-3", "/a.b/c-d"} {
		if !access.LocalPath(good) {
			t.Errorf("%q is refused", good)
		}
	}
	for _, bad := range []string{
		"", "projects", "//evil.example.com", "/\\evil.example.com", "https://evil.example.com", "/a//b", "/..//evil.example.com", "/./x", "/%2f%2Fevil.example.com",
		"/%5cevil.example.com", "/%2e%2e/x", "/a\nb", "/a b", "javascript:alert(1)", "/@evil", "/" + strings.Repeat("a", 512),
	} {
		if access.LocalPath(bad) {
			t.Errorf("%q is accepted", bad)
		}
	}
	w, s := newProviderWorld(t)
	_, _, c, _, _ := w.linked(s)
	r := s.do(newBrowser("192.0.2.47"), "POST", "/v1/access/member/sign-in/provider/start", map[string]string{"organization": "acme", "connection": c.String(), "return_to": "//evil.example.com"})
	if r.status != 401 && r.status != 400 {
		t.Errorf("%d %s", r.status, r.body)
	}
}

func TestAnOrganizationThatDoesNotExistShowsNoProviders(t *testing.T) {
	w, s := newProviderWorld(t)
	w.linked(s)
	s.org("other")
	b := newBrowser("192.0.2.48")
	none := s.do(b, "GET", "/v1/access/member/sign-in/providers?organization=nobody", nil)
	other := s.do(b, "GET", "/v1/access/member/sign-in/providers?organization=other", nil)
	if none.status != 200 || other.status != 200 || string(none.body) != string(other.body) {
		t.Errorf("%d %s, %d %s", none.status, none.body, other.status, other.body)
	}
	// Starting a sign-in is refused the same way, and leaves the same trace.
	refused := func(slug string) reply {
		before := w.kinds()[access.KindSignInRefused]
		r := s.do(b, "POST", "/v1/access/member/sign-in/provider/start", map[string]string{"organization": slug, "connection": uuid.NewString()})
		if n := w.kinds()[access.KindSignInRefused] - before; r.status != 401 || n != 1 {
			t.Errorf("%s: %d %s, %d in the trail", slug, r.status, r.body, n)
		}
		return r
	}
	refused("nobody")
	refused("other")
}
