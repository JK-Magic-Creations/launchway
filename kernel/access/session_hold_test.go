package access_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// change is a request of a table; before, when set, makes what the request needs and returns its path and body.
type change struct {
	name, method, path string
	body               any
	stepUp             bool
	before             func(p *proven) (path string, body any)
}

// proven is someone signed in who has just used their passkey.
type proven struct {
	s    *server
	b    *browser
	a    *webauthntest.Authenticator
	key  *webauthntest.Passkey
	base string // of the operations of their account
}

// stepUpBody starts another step-up and returns the body of its finish; passkeyBody does the same for another passkey.
func (p *proven) stepUpBody() any {
	p.s.t.Helper()
	st := read[access.StartedRequest](p.s.t, must(p.s.t, p.s.do(p.b, "POST", p.base+"/step-up/start", map[string]any{}), 200))
	as, err := p.a.Assert(st.Options.Challenge, p.key)
	if err != nil {
		p.s.t.Fatal(err)
	}
	return map[string]any{"ceremony": st.Ceremony, "credential": as}
}

func (p *proven) passkeyBody() any {
	p.s.t.Helper()
	st := read[access.StartedCreation](p.s.t, must(p.s.t, p.s.do(p.b, "POST", p.base+"/passkeys/start", map[string]any{}), 200))
	_, handle := creation(p.s.t, reply{status: 200, body: mustMarshal(p.s.t, st.Options)})
	_, reg, err := webauthntest.New(origin, "launchway.test").Register(st.Options.Challenge, handle)
	if err != nil {
		p.s.t.Fatal(err)
	}
	return map[string]any{"ceremony": st.Ceremony, "credential": reg}
}

// accountChanges are what an operator and a member both do to their own account.
func accountChanges(base string) []change {
	return []change{
		{name: "sign out", method: "POST", path: base + "/sign-out", body: map[string]any{}},
		{name: "end a session", method: "DELETE", path: base + "/sessions/" + uuid.NewString()},
		{name: "start a step-up", method: "POST", path: base + "/step-up/start", body: map[string]any{}},
		{name: "finish a step-up", method: "POST", before: func(p *proven) (string, any) { return base + "/step-up/finish", p.stepUpBody() }},
		{name: "start a passkey", method: "POST", path: base + "/passkeys/start", body: map[string]any{}, stepUp: true},
		{name: "finish a passkey", method: "POST", stepUp: true, before: func(p *proven) (string, any) { return base + "/passkeys/finish", p.passkeyBody() }},
		{name: "remove a passkey", method: "DELETE", path: base + "/passkeys/" + uuid.NewString(), stepUp: true},
	}
}

func memberChanges(t *testing.T, connection uuid.UUID) []change {
	trip := map[string]string{"connection": connection.String(), "return_to": "/settings"}
	return append(accountChanges("/v1/access/member"),
		change{name: "a name", method: "PUT", path: "/v1/access/member/name", body: map[string]string{"name": "Late"}},
		change{name: "add an SSH key", method: "POST", path: "/v1/access/member/ssh-keys", body: map[string]string{"name": "late", "public_key": newEd25519Line(t)}, stepUp: true},
		change{name: "remove an SSH key", method: "DELETE", path: "/v1/access/member/ssh-keys/" + uuid.NewString(), stepUp: true},
		change{name: "start a link", method: "POST", path: "/v1/access/member/identities", body: trip, stepUp: true},
		change{name: "remove a link", method: "DELETE", path: "/v1/access/member/identities/" + uuid.NewString(), stepUp: true},
		change{name: "start a step-up at a provider", method: "POST", path: "/v1/access/member/step-up/provider/start", body: trip},
		change{name: "a Station pool", method: "POST", path: inAcme + "/station-pools", body: map[string]string{"name": "late"}},
		change{name: "an API token", method: "POST", path: inAcme + "/tokens", body: map[string]any{"name": "late", "role": "viewer"}, stepUp: true},
		change{name: "an invitation", method: "POST", path: invitations, body: map[string]string{"name": "Late", "role": "owner"}, stepUp: true},
		change{name: "turn a connection off", method: "PUT", path: connections + "/" + connection.String() + "/turn-off", body: map[string]any{}, stepUp: true},
	)
}

func operatorChanges() []change {
	const servers = "/v1/installation/role-servers"
	some := uuid.NewString()
	return append(accountChanges("/v1/access"),
		change{name: "a role server", method: "POST", path: servers, body: map[string]string{"role": "devices", "name": "late"}},
		change{name: "a join code", method: "POST", path: servers + "/" + some + "/join-codes", body: map[string]any{"uses": 1}, stepUp: true},
		change{name: "void a join code", method: "DELETE", path: "/v1/installation/role-join-codes/" + some},
		change{name: "revoke a server", method: "POST", path: servers + "/" + some + "/revoke", body: map[string]any{}, stepUp: true},
		change{name: "reject the pending", method: "POST", path: servers + "/" + some + "/reject-pending", body: map[string]any{}},
		change{name: "reject a replica", method: "POST", path: "/v1/installation/role-replicas/" + some + "/reject", body: map[string]any{}},
		change{name: "revoke a replica", method: "POST", path: "/v1/installation/role-replicas/" + some + "/revoke", body: map[string]any{}},
	)
}

func mustMarshal(t testing.TB, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var errPutBack = errors.New("the test puts it back")

// outcome is what a request that was let in before the session ended, or before the proof became too old, is answered.
func (c change) outcome(t *testing.T, how string, r reply) {
	t.Helper()
	want := "unauthenticated"
	if how == "too old" {
		if !c.stepUp {
			if r.status == http.StatusUnauthorized && c.name != "finish a step-up" {
				t.Errorf("%s: %d %s, want it done as before", how, r.status, r.body)
			}
			return
		}
		want = "step_up_required"
	}
	if r.status != http.StatusUnauthorized || r.code(t) != want {
		t.Errorf("%s: %d %s, want %s", how, r.status, r.body, want)
	}
}

// A request that was let in while its session was being ended waits for that and then does nothing, whatever it is; one whose step-up runs
// out while it waits is asked for another. So every change a member and an operator make holds the session in its own transaction.
func TestWhatIsDoneBesideTheEndOfASessionIsNotDone(t *testing.T) {
	w, s := newProviderWorld(t)
	ownerA := webauthntest.New(origin, "launchway.test")
	scope, owner, ownerKey := s.owner("acme", ownerA)
	connection := w.connect(s, owner, "Example ID")
	for _, c := range memberChanges(t, connection) {
		t.Run("member/"+c.name, func(t *testing.T) {
			must(t, s.memberSignIn(owner, "acme", ownerA, ownerKey), http.StatusNoContent)
			sam, a, key, me := s.invited(owner, "Sam Example", "owner")
			person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
			if err != nil {
				t.Fatal(err)
			}
			for _, how := range []string{"too old", "ended"} {
				must(t, s.memberSignIn(sam, "acme", a, key), http.StatusNoContent)
				session := access.SessionIDForTest(sam.cookies[access.PersonCookie])
				w.besideTheEnd(t, &proven{s: s, b: sam, a: a, key: key, base: "/v1/access/member"}, c, how, func(ask func()) error {
					err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
						if lerr := s.svc.LockSessionForTest(ctx, tx, person, session); lerr != nil {
							return lerr
						}
						ask()
						if how == "too old" {
							return errPutBack
						}
						return nil
					})
					if errors.Is(err, errPutBack) {
						return nil
					}
					return err
				})
			}
		})
	}
	admin, a := newBrowser("192.0.2.30"), webauthntest.New(origin, "launchway.test")
	key := s.setup(admin, a)
	for _, c := range operatorChanges() {
		t.Run("operator/"+c.name, func(t *testing.T) {
			for _, how := range []string{"too old", "ended"} {
				must(t, s.signIn(admin, a, key), http.StatusNoContent)
				_, me := s.me(admin)
				w.besideTheEnd(t, &proven{s: s, b: admin, a: a, key: key, base: "/v1/access"}, c, how, func(ask func()) error {
					commit := s.svc.OperatorHeld(t.Context(), me.Operator)
					if how == "ended" {
						if err := commit(); err != nil {
							return err
						}
						commit = s.svc.EndSessionHeld(t.Context(), me.Operator, me.Session)
					}
					ask()
					return commit()
				})
			}
		})
	}
}

// besideTheEnd makes the request of c while the transaction of end holds the session: ask, which end calls in it, returns once the request
// waits, or has answered. How it ends ("too old": the session stands, five minutes later; "ended") decides what the request is answered.
func (w *world) besideTheEnd(t *testing.T, p *proven, c change, how string, end func(ask func()) error) {
	t.Helper()
	path, body := c.path, c.body
	if c.before != nil {
		path, body = c.before(p)
	}
	var blocked bool
	var answer func() reply
	err := end(func() {
		blocked, answer = w.whileWaiting(func() reply { return p.s.do(p.b, c.method, path, body) })
		if how == "too old" {
			w.clk.Advance(301 * time.Second)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !blocked {
		t.Errorf("%s: it did not wait for the session", how)
	}
	c.outcome(t, how, answer())
}

// How long a body takes is up to whoever sends it: a session that ended meanwhile, by its own sign-out or from another device, and a proof
// that became too old, are found once it is there, before anything is said of what it holds.
func TestABodyThatComesAfterTheSessionEndedIsRefused(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	admin, a := newBrowser("192.0.2.30"), webauthntest.New(origin, "launchway.test")
	operatorKey := s.setup(admin, a)
	sam, samA, samKey, _ := s.invited(owner, "Sam Example", "owner")
	for _, who := range []struct {
		name, account, path string
		body                any // not one of the contract, which is not told to someone whose session ended
		p                   *proven
		signIn              func(b *browser) reply
	}{
		{"a member", "/v1/access/member", inAcme + "/station-pools", map[string]any{"none": 1}, &proven{s: s, b: sam, a: samA, key: samKey}, func(b *browser) reply { return s.memberSignIn(b, "acme", samA, samKey) }},
		{"an operator", "/v1/access", "/v1/installation/role-servers", map[string]any{"none": 1}, &proven{s: s, b: admin, a: a, key: operatorKey}, func(b *browser) reply { return s.signIn(b, a, operatorKey) }},
	} {
		phone := newBrowser("192.0.2.31")
		for how, end := range map[string]func(){
			"signed out": func() {
				other := newBrowser(who.p.b.address)
				for name, value := range who.p.b.cookies {
					other.cookies[name] = value
				}
				must(t, s.do(other, "POST", who.account+"/sign-out", map[string]any{}), http.StatusNoContent)
			},
			"ended from another device": func() {
				for _, l := range read[access.SessionList](t, must(t, s.do(phone, "GET", who.account+"/sessions", nil), 200)).Sessions {
					if !l.Current {
						must(t, s.do(phone, "DELETE", who.account+"/sessions/"+l.ID.String(), nil), http.StatusNoContent)
					}
				}
			},
		} {
			must(t, who.signIn(who.p.b), http.StatusNoContent)
			must(t, who.signIn(phone), http.StatusNoContent)
			if r := s.do(who.p.b, "POST", who.path, slowBody{who.body, end}); r.status != http.StatusUnauthorized || r.code(t) != "unauthenticated" {
				t.Errorf("%s, %s: %d %s", who.name, how, r.status, r.body)
			}
		}
		must(t, who.signIn(who.p.b), http.StatusNoContent)
		old := slowBody{who.body, func() { w.clk.Advance(301 * time.Second) }}
		if r := s.do(who.p.b, "POST", who.account+"/passkeys/start", old); r.status != http.StatusUnauthorized || r.code(t) != "step_up_required" {
			t.Errorf("%s, a proof too old: %d %s", who.name, r.status, r.body)
		}
	}
}

// The end of a session waits for a change that the session is making, and then ends it: whoever is told that it has ended knows that
// nothing more comes of it.
func TestTheEndOfASessionWaitsForItsChange(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, a, key, me := s.invited(owner, "Sam Example", "owner")
	phone := newBrowser("192.0.2.31")
	must(t, s.memberSignIn(phone, "acme", a, key), http.StatusNoContent)
	session := access.SessionIDForTest(sam.cookies[access.PersonCookie])
	waits := func(name string, end func() reply) {
		t.Helper()
		var blocked bool
		var answer func() reply
		ask := func() { blocked, answer = w.whileWaiting(end) }
		write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
			if err := s.svc.HoldCaller(ctx, tx, api.AuthzRequest{Principal: heldPrincipal(sam, scope, me), Permission: "stations.manage", Organization: scope.Organization()}); err != nil {
				return err
			}
			ask()
			return nil
		})
		if r := answer(); !blocked || r.status != http.StatusNoContent {
			t.Errorf("%s: waited %v, %d %s", name, blocked, r.status, r.body)
		}
	}
	waits("from another device", func() reply { return s.do(phone, "DELETE", "/v1/access/member/sessions/"+session.String(), nil) })
	must(t, s.memberSignIn(sam, "acme", a, key), http.StatusNoContent)
	waits("by a removal", func() reply { return s.remove(owner, me.Member) })
	admin, oa := newBrowser("192.0.2.30"), webauthntest.New(origin, "launchway.test")
	s.setup(admin, oa)
	_, op := s.me(admin)
	ctx := actortest.As(t.Context(), entry.Actor{Kind: entry.ActorOperator, Ref: op.Operator, Via: entry.ViaSession, TokenRef: op.Session}, uuid.New())
	commit := s.svc.ChangeByOperatorHeld(ctx, op.Operator)
	blocked, answer := w.whileWaiting(func() reply { return s.do(admin, "POST", "/v1/access/sign-out", map[string]any{}) })
	if err := commit(); err != nil {
		t.Fatal(err)
	}
	if r := answer(); !blocked || r.status != http.StatusNoContent {
		t.Errorf("an operator: waited %v, %d %s", blocked, r.status, r.body)
	}
}

// What ends a session takes the person, or the connection it came through, before the session. A change takes them in the same order, so one
// that came first to the member waits with nothing in its hands that the other needs, and is then refused.
func TestAChangeTakesItsLocksInTheOrderOfTheEndOfASession(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	org := scope.Organization().ID()
	c := w.connect(s, owner, "Example ID")
	_, text := s.inviteTo(owner, "Sam Example", "viewer")
	sam := newBrowser("192.0.2.88")
	w.idp.SignInAs("sub-sam")
	accept := map[string]string{"invitation": text, "connection": c.String()}
	must(t, s.finish(sam, w.trip(s, sam, "/v1/access/invitations/provider/start", accept)), 200)
	_, me := s.memberMe(sam)
	person, err := s.svc.PersonOf(t.Context(), org, me.Member)
	if err != nil {
		t.Fatal(err)
	}
	for _, end := range []struct {
		name        string
		first, then func(ctx context.Context, tx tenancy.Tx) error
	}{
		{"the connection is turned off",
			func(ctx context.Context, tx tenancy.Tx) error { return access.LockConnectionForTest(ctx, tx, org, c) },
			func(ctx context.Context, tx tenancy.Tx) error {
				if err := s.svc.TurnOffIdentityConnection(ctx, tx, scope, c); err != nil {
					return err
				}
				return errPutBack
			}},
		{"every session of the person is ended",
			func(ctx context.Context, tx tenancy.Tx) error { return access.LockPersonForTest(ctx, tx, person) },
			func(ctx context.Context, tx tenancy.Tx) error { return s.svc.EndAllForTest(ctx, tx, person) }},
	} {
		var blocked bool
		var answer func() reply
		ask := func() {
			blocked, answer = w.whileWaiting(func() reply {
				return s.do(sam, "PUT", "/v1/access/member/name", map[string]string{"name": "Late"})
			})
		}
		err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if ferr := end.first(ctx, tx); ferr != nil {
				return ferr
			}
			ask()
			return end.then(ctx, tx)
		})
		want := http.StatusUnauthorized
		if errors.Is(err, errPutBack) {
			err, want = nil, http.StatusNoContent
		}
		if err != nil {
			t.Errorf("%s: %v", end.name, err)
		}
		if r := answer(); !blocked || r.status != want {
			t.Errorf("%s: waited %v, %d %s", end.name, blocked, r.status, r.body)
		}
	}
}

// Two people with several browsers each, and an operator, do at once everything that takes the locks of a member, a person, a connection
// and a session, and end each other's sessions while they do: no two transactions wait for each other, and nobody is told of a failure.
func TestSessionsEndBesideChangesWithoutADeadlock(t *testing.T) {
	w, s := newProviderWorld(t)
	scope, owner, connection, _, _ := w.linked(s)
	admin, oa := newBrowser("192.0.2.30"), webauthntest.New(origin, "launchway.test")
	operatorKey := s.setup(admin, oa)
	keeper, ka, keeperKey, _ := s.invited(owner, "Kit Example", "owner")
	c := &crowd{s: s, done: map[string]int{}}
	turn := connections + "/" + connection.String()
	var people [2]uuid.UUID
	for i := range people {
		_, a, key, me := s.invited(owner, "Sam Example", "owner")
		var err error
		if people[i], err = s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member); err != nil {
			t.Fatal(err)
		}
		for n := range 3 {
			c.join(fmt.Sprintf("person %d", i), "/v1/access/member", newBrowser(fmt.Sprintf("192.0.2.%d", 100+10*i+n)),
				func(b *browser) reply { return s.memberSignIn(b, "acme", a, key) },
				change{method: "PUT", path: "/v1/access/member/name", body: map[string]string{"name": "Sam"}},
				change{method: "POST", path: "/v1/access/member/ssh-keys", body: map[string]string{"name": "k", "public_key": newEd25519Line(t)}},
				change{method: "POST", path: inAcme + "/tokens", body: map[string]any{"name": "t", "role": "viewer"}},
				change{method: "PUT", path: members + "/" + me.Member.String() + "/role", body: map[string]string{"role": "owner"}},
				change{method: "PUT", path: turn + "/turn-off", body: map[string]any{}},
				change{method: "DELETE", path: "/v1/access/member/identities/" + uuid.NewString()},
				change{method: "PUT", path: turn + "/turn-on", body: map[string]any{}},
				change{method: "POST", path: "/v1/access/member/sign-out", body: map[string]any{}})
		}
	}
	for n := range 2 {
		c.join("operator", "/v1/access", newBrowser(fmt.Sprintf("192.0.2.%d", 130+n)),
			func(b *browser) reply { return s.signIn(b, oa, operatorKey) },
			change{method: "DELETE", path: "/v1/access/passkeys/" + uuid.NewString()},
			change{method: "POST", path: "/v1/installation/role-servers", body: map[string]string{"role": "devices", "name": "east"}},
			change{method: "POST", path: "/v1/access/sign-out", body: map[string]any{}})
	}
	c.wg.Go(func() {
		for range 20 {
			if err := s.svc.SweepForTest(t.Context()); err != nil {
				t.Errorf("the sweep: %v", err)
			}
			for _, p := range people {
				end := func(ctx context.Context, tx tenancy.Tx) error { return s.svc.EndAllForTest(ctx, tx, p) }
				if err := wall.InOrg(asMemberOf(t), scope, tenancy.Options{}, end); err != nil {
					t.Errorf("end all: %v", err)
				}
			}
		}
	})
	c.wg.Wait()
	// After the sweep, which goes by the clock of the database, for which a session of the test's clock is long over.
	must(t, s.memberSignIn(keeper, "acme", ka, keeperKey), http.StatusNoContent)
	c.removals(t, keeper)
	for _, want := range []string{"remove another: 204", "remove oneself: 204", "person 0: 204", "person 1: 201", "operator: 204", "operator: 201"} {
		if c.done[want] == 0 {
			t.Errorf("nothing was done of %q: %v", want, c.done)
		}
	}
}

// crowd are browsers that work at once; done counts what they were answered.
type crowd struct {
	s    *server
	wg   sync.WaitGroup
	mu   sync.Mutex
	done map[string]int
}

// removal is a removal of a member, who signs in beside it with the passkey.
type removal struct {
	name         string
	mayBeEnded   bool
	member       uuid.UUID
	authenticate *webauthntest.Authenticator
	passkey      *webauthntest.Passkey
}

// removals has Owners remove a member, and themselves, while the one who is removed signs in with a browser that holds the session the removal
// is made with. A sign-in may be refused, as its member is gone. It never fails: the database may end it for a deadlock, and it is run again.
// A removal of another may be the one that is ended, which is a conflict that changed nothing; a removal of oneself has no such pair.
func (c *crowd) removals(t *testing.T, owner *browser) {
	for range 6 {
		boss, a, key, me := c.s.invited(owner, "Lee Example", "owner")
		_, other, otherKey, gone := c.s.invited(owner, "Kim Example", "viewer")
		for _, turn := range []removal{{"remove another", true, gone.Member, other, otherKey}, {"remove oneself", false, me.Member, a, key}} {
			beside := newBrowser("192.0.2.89")
			maps.Copy(beside.cookies, boss.cookies)
			var both sync.WaitGroup
			both.Go(func() {
				if r := c.s.memberSignIn(beside, "acme", turn.authenticate, turn.passkey); r.status >= 500 || r.status == http.StatusNotFound || strings.Contains(string(r.body), "concurrent change") {
					t.Errorf("%s: the sign-in beside it: %d %s", turn.name, r.status, r.body)
				}
			})
			both.Go(func() {
				r := c.s.remove(boss, turn.member)
				ended := strings.Contains(string(r.body), "concurrent change")
				if r.status >= 500 || ended && !turn.mayBeEnded {
					t.Errorf("%s: %d %s", turn.name, r.status, r.body)
				}
				c.mu.Lock()
				c.done[fmt.Sprintf("%s: %d", turn.name, r.status)]++
				c.mu.Unlock()
			})
			both.Wait()
			if turn.mayBeEnded { // the sign-in ended the session of the one who removes
				must(t, c.s.memberSignIn(boss, "acme", a, key), http.StatusNoContent)
			}
		}
	}
}

// An Owner who removes themselves takes their person before their session, as everything that ends a session does: beside the end of all their
// sessions the removal waits with nothing in its hands that the end needs, and is then refused.
func TestARemovalOfOneselfTakesThePersonBeforeTheSession(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, _, _, me := s.invited(owner, "Sam Example", "owner")
	person, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), me.Member)
	if err != nil {
		t.Fatal(err)
	}
	var blocked bool
	var answer func() reply
	ask := func() { blocked, answer = w.whileWaiting(func() reply { return s.remove(sam, me.Member) }) }
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		if lerr := access.LockPersonForTest(ctx, tx, person); lerr != nil {
			return lerr
		}
		ask()
		return s.svc.EndAllForTest(ctx, tx, person)
	})
	if r := answer(); !blocked || r.status != http.StatusUnauthorized {
		t.Errorf("waited %v, %d %s", blocked, r.status, r.body)
	}
}

// A sign-in ends the session its browser held, which may be another person's: it takes that person first, as whatever ends a session
// does. Here a removal stands in for that: it holds Sam and Sam's sessions while Kim signs in with Sam's browser, and then wants Kim. The
// sign-in waits with nothing of Kim's in its hands, so the two do not wait for each other.
func TestASignInTakesThePersonOfTheSessionItReplacesFirst(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	scope, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, _, _, me := s.invited(owner, "Sam Example", "owner")
	_, a, key, other := s.invited(owner, "Kim Example", "viewer")
	person := func(member uuid.UUID) uuid.UUID {
		p, err := s.svc.PersonOf(t.Context(), scope.Organization().ID(), member)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	removing, removed := person(me.Member), person(other.Member)
	shared := newBrowser("192.0.2.89")
	maps.Copy(shared.cookies, sam.cookies)
	var blocked bool
	var answer func() reply
	ask := func() {
		blocked, answer = w.whileWaiting(func() reply { return s.memberSignIn(shared, "acme", a, key) })
	}
	write(t, scope, func(ctx context.Context, tx tenancy.Tx) error {
		if err := s.svc.EndAllForTest(ctx, tx, removing); err != nil {
			return err
		}
		ask()
		// Longer than the database takes to look for a deadlock, so the sign-in has looked, and it is this transaction that is ended if
		// the two wait for each other.
		pause, done := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer done()
		<-pause.Done()
		return access.LockPersonForTest(ctx, tx, removed)
	})
	if r := answer(); !blocked || r.status != http.StatusNoContent {
		t.Errorf("waited %v, %d %s", blocked, r.status, r.body)
	}
}

// Whoever uses up what a member may do, a program on a lost laptop say, cannot keep the member from ending that session or signing out: these
// have a limit of their own, which holds them too.
func TestASessionIsEndedWhenItsMembersRequestsAreUsedUp(t *testing.T) {
	s := newWorld(t).server()
	_, owner, _ := s.owner("acme", webauthntest.New(origin, "launchway.test"))
	sam, a, key, _ := s.invited(owner, "Sam Example", "owner")
	phone := newBrowser("192.0.2.31")
	must(t, s.memberSignIn(phone, "acme", a, key), http.StatusNoContent)
	lost := access.SessionIDForTest(sam.cookies[access.PersonCookie])
	used := false
	for range 2 * api.DefaultBuckets().Caller.Burst {
		if used = s.do(sam, "GET", "/v1/access/member/me", nil).status == http.StatusTooManyRequests; used {
			break
		}
	}
	if !used {
		t.Fatal("the member's requests were not used up")
	}
	must(t, s.do(phone, "DELETE", "/v1/access/member/sessions/"+lost.String(), nil), http.StatusNoContent)
	limited := false
	for range 2 * api.DefaultBuckets().Ending.Burst {
		limited = limited || s.do(phone, "DELETE", "/v1/access/member/sessions/"+uuid.NewString(), nil).status == http.StatusTooManyRequests
	}
	if !limited {
		t.Error("the requests that end a session have no limit")
	}
}

// join has a browser sign in, do the steps and end the other sessions of its person or operator, twelve times. A session may end at any
// moment, so a step may be refused; none may fail, or be ended by the database for a deadlock, which is answered as a conflict with a concurrent change.
func (c *crowd) join(name, account string, b *browser, signIn func(b *browser) reply, steps ...change) {
	count := func(what string, r reply) {
		c.mu.Lock()
		c.done[fmt.Sprintf("%s: %d", name, r.status)]++
		c.mu.Unlock()
		if r.status >= 500 || what == "sign in" && r.status == http.StatusNotFound || strings.Contains(string(r.body), "concurrent change") {
			c.s.t.Errorf("%s, %s: %d %s", name, what, r.status, r.body)
		}
	}
	c.wg.Go(func() {
		for range 12 {
			count("sign in", signIn(b))
			for _, step := range steps {
				count(step.method+" "+step.path, c.s.do(b, step.method, step.path, step.body))
			}
			for _, other := range sessionsOf(c.s, b, account) {
				count("end a session", c.s.do(b, "DELETE", account+"/sessions/"+other.String(), nil))
			}
		}
	})
}

// sessionsOf are the other sessions of whoever the browser is signed in as, none when it is not.
func sessionsOf(s *server, b *browser, account string) []uuid.UUID {
	r := s.do(b, "GET", account+"/sessions", nil)
	if r.status != http.StatusOK {
		return nil
	}
	var out []uuid.UUID
	for _, l := range read[access.SessionList](s.t, r).Sessions {
		if !l.Current {
			out = append(out, l.ID)
		}
	}
	return out
}
