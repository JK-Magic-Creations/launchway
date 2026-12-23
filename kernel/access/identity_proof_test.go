package access_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// throughProvider is a new browser whose session began at the provider just now.
func (w *world) throughProvider(s *server, connection uuid.UUID, address string) *browser {
	w.t.Helper()
	b := newBrowser(address)
	must(w.t, s.finish(b, w.signInTrip(s, b, connection)), 200)
	return b
}

func needsPasskey(t *testing.T, what string, r reply) {
	t.Helper()
	if r.status != 401 && r.status != 403 || r.code(t) != "step_up_required" || !strings.Contains(string(r.body), "passkey") {
		t.Errorf("%s on a provider's word: %d %s", what, r.status, r.body)
	}
}

// Whoever runs a provider of one Organization can speak for its members, and a person is one in all of theirs: a provider's word changes
// nothing that would let someone in to the other Organization, or here once the provider is turned off.
func TestAProvidersWordMakesNoLastingCredential(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, a, key := w.linked(s)
	_, me := s.memberMe(owner)
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	beta := s.org("beta")
	if _, err = s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleOwner); err != nil {
		t.Fatal(err)
	}
	held := read[access.PasskeyList](t, s.do(owner, "GET", "/v1/access/member/passkeys", nil)).Passkeys[0].ID.String()
	b := w.throughProvider(s, c, "192.0.2.60")
	if _, who := s.memberMe(b); who.ProvedBy != "provider" {
		t.Errorf("proved by %q", who.ProvedBy)
	}
	line := newEd25519Line(t)
	second := w.connect(s, owner, "Second")
	attempts := func() map[string]reply {
		return map[string]reply{
			"start a passkey":                        s.do(b, "POST", "/v1/access/member/passkeys/start", map[string]any{}),
			"remove a passkey":                       s.do(b, "DELETE", "/v1/access/member/passkeys/"+held, nil),
			"add an SSH key":                         s.do(b, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": line}),
			"link an account":                        s.do(b, "POST", "/v1/access/member/identities", map[string]string{"connection": second.String()}),
			"choose a provider":                      s.do(b, "POST", connections, map[string]string{"name": "Third", "issuer": "https://id.example.com/third/", "client_id": "a", "client_secret": "b"}),
			"replace what a provider is believed by": s.do(b, "PUT", connections+"/"+second.String()+"/credentials", map[string]string{"client_id": "a", "client_secret": "b"}),
			"turn a provider on":                     s.do(b, "PUT", connections+"/"+second.String()+"/turn-on", map[string]any{}),
			"add a deploy key":                       s.do(b, "POST", deployKeysPath, map[string]any{"name": "tool", "public_key": line, "repositories": []string{uuid.NewString()}}),
		}
	}
	for what, r := range attempts() {
		needsPasskey(t, what, r)
	}
	// Asking the provider again is still the provider's word.
	must(t, s.finish(b, w.trip(s, b, "/v1/access/member/step-up/provider/start", map[string]string{"connection": c.String()})), 200)
	for what, r := range attempts() {
		needsPasskey(t, what, r)
	}
	s.memberStepUp(b, a, key)
	if _, who := s.memberMe(b); who.ProvedBy != "passkey" {
		t.Errorf("after the passkey, proved by %q", who.ProvedBy)
	}
	added := read[access.SSHKeyJSON](t, must(t, s.do(b, "POST", "/v1/access/member/ssh-keys", map[string]string{"name": "laptop", "public_key": line}), 201))
	again := w.throughProvider(s, c, "192.0.2.61")
	needsPasskey(t, "remove an SSH key", s.do(again, "DELETE", "/v1/access/member/ssh-keys/"+added.ID.String(), nil))
}

// registerPasskey starts and finishes the registration of a passkey in the browser, and returns the answer of the finish.
func (s *server) registerPasskey(b *browser, between func()) reply {
	s.t.Helper()
	start := read[access.StartedCreation](s.t, must(s.t, s.do(b, "POST", "/v1/access/member/passkeys/start", map[string]any{}), 200))
	options, err := json.Marshal(start.Options)
	if err != nil {
		s.t.Fatal(err)
	}
	_, handle := creation(s.t, reply{status: 200, body: options})
	_, reg, err := webauthntest.New(origin, "launchway.test").Register(start.Options.Challenge, handle)
	if err != nil {
		s.t.Fatal(err)
	}
	between()
	return s.do(b, "POST", "/v1/access/member/passkeys/finish", map[string]any{"ceremony": start.Ceremony, "credential": reg})
}

// A person with no passkey adds their first after a sign-in through the provider, once, and only while the provider's Organization is the
// one they belong to: also when the other membership arrives while the browser makes the passkey.
func TestAFirstPasskeyNeedsOneOrganization(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, b, _ := w.acceptByProvider(s, "sub-sam")
	_, me := s.memberMe(b)
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	beta := s.org("beta")
	needsPasskey(t, "finish a first passkey in two Organizations", s.registerPasskey(b, func() {
		if _, jerr := s.svc.JoinForTest(t.Context(), person, beta.Organization().ID(), access.RoleViewer); jerr != nil {
			t.Fatal(jerr)
		}
	}))
	needsPasskey(t, "start a first passkey in two Organizations", s.do(b, "POST", "/v1/access/member/passkeys/start", map[string]any{}))

	w, s = newProviderWorld(t)
	_, b, _ = w.acceptByProvider(s, "sub-sam")
	must(t, s.registerPasskey(b, func() {}), 204)
	needsPasskey(t, "a second passkey", s.do(b, "POST", "/v1/access/member/passkeys/start", map[string]any{}))
}

// token makes a token with the browser at path and returns its text and id.
func (s *server) token(b *browser, path string) (text, id string) {
	s.t.Helper()
	got := read[access.CreatedToken](s.t, must(s.t, s.do(b, "POST", path, map[string]any{"name": "tool", "role": "viewer"}), 201))
	return got.Token, got.ID.String()
}

func (s *server) tokenStatus(text string) int {
	return s.do(newBrowser("192.0.2.62"), "GET", connections, nil, "Authorization", "Bearer "+text).status
}

// onlyPasskeyTokensLive wants the tokens made through a provider refused and the ones made after a passkey taken.
func (s *server) onlyPasskeyTokensLive(through, kept []string) {
	s.t.Helper()
	for i, text := range through {
		if got := s.tokenStatus(text); got != 401 {
			s.t.Errorf("token %d made through the provider: %d", i, got)
		}
	}
	for i, text := range kept {
		if s.tokenStatus(text) == 401 {
			s.t.Errorf("token %d made after a passkey ended", i)
		}
	}
}

// Nothing made through a provider outlives its connection: the tokens made on its word, the member's own and a service account's, end
// with the link, with turning the connection off and with removing it, on every server; one made after a passkey stays.
func TestNothingMadeThroughAProviderOutlivesItsConnection(t *testing.T) {
	for name, end := range map[string]func(w *world, s *server, owner *browser, c uuid.UUID) reply{
		"unlink": func(w *world, s *server, owner *browser, _ uuid.UUID) reply {
			link := read[access.MemberIdentityList](w.t, s.do(owner, "GET", "/v1/access/member/identities", nil)).Identities[0].ID.String()
			return s.do(owner, "DELETE", "/v1/access/member/identities/"+link, nil)
		},
		"turn off": func(_ *world, s *server, owner *browser, c uuid.UUID) reply {
			return s.do(owner, "PUT", connections+"/"+c.String()+"/turn-off", map[string]any{})
		},
		"remove": func(_ *world, s *server, owner *browser, c uuid.UUID) reply {
			return s.do(owner, "DELETE", connections+"/"+c.String(), nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			w, s := newProviderWorld(t)
			second := w.server()
			s.run()
			second.run()
			w.tick(s, second)
			_, owner, c, a, key := w.linked(s)
			account := read[access.ServiceAccountJSON](t, must(t, s.do(owner, "POST", "/v1/organizations/acme/service-accounts", map[string]string{"name": "deployer", "kind": "service", "role": "viewer"}), 201))
			accountTokens := "/v1/organizations/acme/service-accounts/" + account.ID.String() + "/tokens"
			b := w.throughProvider(s, c, "192.0.2.63")
			var through []string
			mine, id := s.token(b, "/v1/organizations/acme/tokens")
			theirs, _ := s.token(b, accountTokens)
			through = append(through, mine, theirs)
			s.memberStepUp(b, a, key)
			kept, _ := s.token(b, "/v1/organizations/acme/tokens")
			keptToo, _ := s.token(owner, accountTokens)
			listed := read[access.TokenPage](t, s.do(owner, "GET", "/v1/organizations/acme/tokens", nil))
			for _, i := range listed.Items {
				if (i.ID.String() == id) != (i.Connection != nil && *i.Connection == c) {
					t.Errorf("listed %+v", i)
				}
			}
			for _, on := range []*server{s, second} {
				for _, text := range append([]string{kept, keptToo}, through...) {
					if on.tokenStatus(text) == 401 {
						t.Fatal("a live token is refused")
					}
				}
			}
			must(t, end(w, s, owner, c), 204)
			w.tick(s, second)
			w.tick(s, second)
			for _, on := range []*server{s, second} {
				on.onlyPasskeyTokensLive(through, []string{kept, keptToo})
				if status, _ := on.memberMe(b); status != 401 {
					t.Errorf("the session that began there: %d", status)
				}
			}
			for _, i := range read[access.TokenPage](t, s.do(owner, "GET", "/v1/organizations/acme/tokens", nil)).Items {
				if i.ID.String() == id && i.RevokeReason != access.RevokedByMaker {
					t.Errorf("the token ended because %q", i.RevokeReason)
				}
			}
		})
	}
}

// A token asked for on the word of a connection that ends beside it is refused, or seen and ended: never left.
func TestATokenAndTheEndOfItsLinkDoNotPassEachOther(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, c, _, _ := w.linked(s)
	_, me := s.memberMe(owner)
	mint := func() (err error) {
		return wall.InOrg(asOperator(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err = s.svc.MintToken(ctx, tx, scope, access.NewToken{Holder: access.TokenHolder{Kind: access.HolderMember, ID: me.Member}, Name: "tool", Role: "viewer",
				Life: access.PersonalLife, CreatedByKind: access.MadeByMember, CreatedBy: me.Member, Provider: c})
			return err
		})
	}
	if err := mint(); err != nil {
		t.Fatal(err)
	}
	must(t, s.do(owner, "PUT", connections+"/"+c.String()+"/turn-off", map[string]any{}), 204)
	if mint() == nil {
		t.Error("a token was made on the word of a connection that is off")
	}
	must(t, s.do(owner, "PUT", connections+"/"+c.String()+"/turn-on", map[string]any{}), 200)
	link := read[access.MemberIdentityList](t, s.do(owner, "GET", "/v1/access/member/identities", nil)).Identities[0].ID.String()
	must(t, s.do(owner, "DELETE", "/v1/access/member/identities/"+link, nil), 204)
	if mint() == nil {
		t.Error("a token was made on the word of a link that is gone")
	}
}

// A link asks for a sign-in at the provider during the trip: a session someone left open there links nobody's account.
func TestALinkNeedsAFreshSignInAtTheProvider(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	c := w.connect(s, owner, "Example ID")
	for _, f := range []idprovidertest.Fault{idprovidertest.NoAuthTime, idprovidertest.OldAuthTime} {
		w.idp.Break(f)
		if r := w.link(s, owner, c, "sub-alex"); r.status != 422 || !strings.Contains(string(r.body), "auth_time") {
			t.Errorf("%s: %d %s", f, r.status, r.body)
		}
		if ask := w.idp.LastAsk(); ask.Get("max_age") != "0" || ask.Get("prompt") != "login" {
			t.Errorf("asked %v", ask)
		}
	}
	w.idp.Break(idprovidertest.None)
	must(t, w.link(s, owner, c, "sub-alex"), 200)
}

// A passkey step-up of a session that began at a provider gives none once the connection is off, whatever the session's memory says.
func TestAStepUpDoesNotOutliveTheConnection(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, c, a, key := w.linked(s)
	b := w.throughProvider(s, c, "192.0.2.64")
	start := s.do(b, http.MethodPost, "/v1/access/member/step-up/start", map[string]any{})
	st := read[access.StartedRequest](t, must(t, start, 200))
	assertion, err := a.Assert(st.Options.Challenge, key)
	if err != nil {
		t.Fatal(err)
	}
	must(t, s.do(owner, "PUT", connections+"/"+c.String()+"/turn-off", map[string]any{}), 204)
	r := s.do(b, http.MethodPost, "/v1/access/member/step-up/finish", map[string]any{"ceremony": st.Ceremony, "credential": assertion})
	if r.status != 401 || len(r.cookies) != 0 {
		t.Errorf("a step-up after the connection was turned off: %d %s", r.status, r.body)
	}
}

// Trips that are over are removed by a job of the Organization, a batch at a time, and one that may still end is left; a connection takes
// its trips with it.
func TestTripsAreSweptAndGoWithTheirConnection(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, _, c, a, key := w.linked(s)
	units := worktest.Units{Module: "access", Recorder: w.rec, Checker: wall.Checker(t, w.cell)}
	sweep := func() {
		if err := units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
			return access.SweepTrips(w.clk)(ctx, u, nil)
		}); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int64 {
		n, err := s.svc.TripsForTest(t.Context(), scope.Organization().ID())
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	b := newBrowser("192.0.2.65")
	again := w.signInTrip(s, b, c)
	if n := count(); n != 1 {
		t.Fatalf("%d trips, want the link's alone: one under way keeps nothing", n)
	}
	must(t, s.finish(b, again), 200)
	if n := count(); n != 2 {
		t.Fatalf("%d trips, want the link's and the sign-in's", n)
	}
	sweep()
	if n := count(); n != 2 {
		t.Errorf("%d trips are left of two that are not over", n)
	}
	w.clk.Advance(access.CeremonyLife + 2*time.Hour)
	sweep()
	if n := count(); n != 0 {
		t.Errorf("%d trips are left", n)
	}
	if n := w.ledgerKinds(scope)[access.KindTripsSwept]; n != 1 {
		t.Errorf("%d entries of the sweeps, want one: a run that removes nothing records nothing", n)
	}
	must(t, s.finish(b, w.signInTrip(s, b, c)), 200)
	if n := count(); n != 1 {
		t.Fatalf("%d trips before the connection goes, want one", n)
	}
	fresh := newBrowser("192.0.2.66")
	must(t, s.memberSignIn(fresh, "acme", a, key), 204)
	must(t, s.do(fresh, "DELETE", connections+"/"+c.String(), nil), 204)
	if n := count(); n != 0 {
		t.Errorf("%d trips outlive their connection", n)
	}
}

// What a machine joins with, and the word that lets it in, outlive every session: they ask for a passkey. With one, in a session that
// began at the provider too, they work as they do for any Owner.
func TestAProvidersWordLetsNoMachineJoin(t *testing.T) {
	w, s := newProviderWorld(t)
	_, owner, c, a, key := w.linked(s)
	const org = "/v1/organizations/acme"
	pool := read[access.Pool](t, must(t, s.do(owner, "POST", org+"/station-pools", map[string]string{"name": "linux"}), 201))
	srv := read[access.RoleServerView](t, must(t, s.do(owner, "POST", org+"/role-servers", map[string]string{"role": "devices", "name": "east"}), 201))
	stations, servers := org+"/station-pools/"+pool.ID.String()+"/join-codes", org+"/role-servers/"+srv.ID.String()+"/join-codes"
	f := &roleAPI{t: t, w: w, s: s, org: "acme", owner: owner}
	_, code := f.issue(true, srv.ID, 2)
	joined := f.joined(code.Code)
	replica := org + "/role-replicas/" + joined.Replica.String()
	shown := read[access.RoleReplicaView](t, must(t, s.do(owner, "GET", replica, nil), 200))
	b := w.throughProvider(s, c, "192.0.2.62")
	stationCode, serverCode := map[string]any{"labels": []string{}, "uses": 1}, map[string]any{"uses": 1}
	needsPasskey(t, "issue a Station's join code", s.do(b, "POST", stations, stationCode))
	needsPasskey(t, "issue a server's join code", s.do(b, "POST", servers, serverCode))
	needsPasskey(t, "confirm a replica", s.do(b, "POST", replica+"/confirm", map[string]string{"fingerprint": shown.Fingerprint}))
	if still := read[access.RoleReplicaView](t, must(t, s.do(owner, "GET", replica, nil), 200)); still.State != shown.State {
		t.Errorf("the replica is %s after a refused confirmation, and was %s", still.State, shown.State)
	}
	s.memberStepUp(b, a, key)
	must(t, s.do(b, "POST", stations, stationCode), 201)
	must(t, s.do(b, "POST", servers, serverCode), 201)
	must(t, s.do(b, "POST", replica+"/confirm", map[string]string{"fingerprint": shown.Fingerprint}), 200)
	// An Owner's passkey need not be a recent one for a Station's code, as before.
	w.clk.Advance(10 * time.Minute)
	must(t, s.do(owner, "POST", stations, stationCode), 201)
}

// A server that still holds the session in memory adds no first passkey and no link once the connection is off.
func TestAFirstPasskeyNeedsTheConnectionOn(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, b, c := w.acceptByProvider(s, "sub-sam")
	_, me := s.memberMe(b)
	org := scope.Organization().ID()
	person, err := s.svc.PersonOf(t.Context(), org, me.Member)
	if err != nil {
		t.Fatal(err)
	}
	m := access.Member{Person: person, Org: org, Member: me.Member, Provider: c}
	must(t, s.do(b, "POST", "/v1/access/member/passkeys/start", map[string]any{}), 200)
	// Another Owner has a passkey, so the connection may go.
	beta, other, _ := s.owner("beta", webauthntest.New(origin, "launchway.test"))
	_, them := s.memberMe(other)
	second, err := s.svc.PersonOf(t.Context(), beta.Organization().ID(), them.Member)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.svc.JoinForTest(t.Context(), second, org, access.RoleOwner); err != nil {
		t.Fatal(err)
	}
	err = wall.InOrg(asOperator(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return s.svc.TurnOffIdentityConnection(ctx, tx, scope, c)
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.svc.StartMemberPasskey(t.Context(), m); !errors.Is(err, access.ErrRefused) {
		t.Errorf("a passkey on the word of a connection that is off: %v", err)
	}
	if _, err = s.svc.StartIdentityLink(t.Context(), "192.0.2.90", m, m.Provider, "/account"); !errors.Is(err, access.ErrRefused) {
		t.Errorf("a link on the word of a connection that is off: %v", err)
	}
}

// A change of role that waited for one that made the member an Owner reads the role it has now: the only Owner who can sign in does not
// slip out because the list of Owners is older than the wait.
func TestAnOwnerMadeWhileAChangeWaitedKeepsTheWayIn(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope := s.org("acme")
	org := scope.Organization().ID()
	for range 2 {
		if _, err := s.svc.AddBareMemberForTest(asOperator(t), org, access.RoleOwner); err != nil {
			t.Fatal(err)
		}
	}
	beta, b, _ := s.owner("beta", webauthntest.New(origin, "launchway.test"))
	_, me := s.memberMe(b)
	person, err := s.svc.PersonOf(t.Context(), beta.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	member, err := s.svc.JoinForTest(t.Context(), person, org, access.RoleViewer)
	if err != nil {
		t.Fatal(err)
	}
	change := func(role string, then func()) error {
		return wall.InOrg(asOperator(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, cerr := s.svc.ChangeRole(ctx, tx, scope, member, role)
			then()
			return cerr
		})
	}
	demoted := make(chan error, 1)
	watch := testlib.Watch(t, w.url)
	if err = change(access.RoleOwner, func() {
		go func() { demoted <- change(access.RoleViewer, func() {}) }()
		// It waits for the lock of the Owners; one that did not wait has answered, and the test says what.
		for len(demoted) == 0 && !watch.LockWaiting(t.Context()) {
			runtime.Gosched()
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err = <-demoted; !errors.Is(err, access.ErrLastWayIn) {
		t.Errorf("the only Owner who can sign in gave up the role: %v", err)
	}
}

// During a rollout a server of the older build takes a provider's word for a passkey, so no connection is turned on before the removing
// migrations, which run when those servers have stopped, are all recorded.
func TestNoConnectionIsTurnedOnBeforeTheOlderBuildIsGone(t *testing.T) {
	for _, held := range []string{"contract_identity_connections_recorded", "contract_validate_session_proof", ""} {
		database := ""
		if held != "" {
			database = testlib.DatabaseURLAwaitingKernel(t, held)
		}
		w, s := newProviderWorldOn(t, database)
		_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
		c := read[access.IdentityConnectionJSON](t, must(t, s.do(owner, "POST", connections, w.newConnection("Example ID")), 201))
		answer := s.do(owner, "PUT", connections+"/"+c.ID.String()+"/turn-on", map[string]any{})
		if held == "" {
			must(t, answer, 200)
			continue
		}
		if must(t, answer, 422); !strings.Contains(string(answer.body), "removing migrations") || !strings.Contains(string(answer.body), "older release has stopped") {
			t.Errorf("%s held: the answer does not say what to wait for: %s", held, answer.body)
		}
		if listed := must(t, s.do(owner, "GET", connections, nil), 200); strings.Contains(string(listed.body), `"state":"on"`) {
			t.Errorf("%s held: the connection is on: %s", held, listed.body)
		}
	}
}
