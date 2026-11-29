package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/forge/gitssh"
	"github.com/jk-magic-creations/launchway/internal/forge/sshkeys"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Stale access: what a person's credentials may do is judged by who the person is NOW (their account's state and role),
// never by the groups they had at their last sign-in. One person of each kind holds every credential an account can
// hold, and each test changes the account and asks every credential again.
//
//	local     a built-in account (role in the account, group launchway:local:<role>)
//	provider  someone signed in through an identity provider (groups from the provider)

type credentials struct {
	local         bool
	token, cookie string
	key           ssh.PublicKey
	keyID         string
}

type accessEnv struct {
	*wallGit
	sc   store.Scope
	cred map[string]*credentials
}

func newAccessEnv(t *testing.T) *accessEnv {
	t.Helper()
	g := newWallGit(t)
	pol, err := auth.NewPolicy([]auth.Binding{{Group: "admins", Role: auth.Admin},
		{Group: auth.LocalGroup(auth.Admin), Role: auth.Admin}, {Group: auth.LocalGroup(auth.Operator), Role: auth.Operator},
		{Group: auth.LocalGroup(auth.Viewer), Role: auth.Viewer}})
	if err != nil {
		t.Fatal(err)
	}
	g.api.Auth.Policy = pol
	g.api.BasePolicy = func(store.Scope) *auth.Policy { return pol }
	if _, err := g.eng.StoreEnv().DB.Exec(`UPDATE bases SET host = ? WHERE id = ?`, "live.test", string(g.eng.LiveScope().ID())); err != nil {
		t.Fatal(err)
	}
	return &accessEnv{wallGit: g, sc: g.eng.LiveScope(), cred: map[string]*credentials{}}
}

// person makes an account with a token, a session and an SSH key, as the groups it signed in with.
func (e *accessEnv) person(t *testing.T, name, kind, role string) *credentials {
	t.Helper()
	now := time.Now().UnixMilli()
	groups := []string{"admins"}
	if kind == "local" {
		groups = []string{auth.LocalGroup(roleOf(role))}
		if err := e.eng.Identity().CreateLocalAccount(e.sc, &store.LocalAccount{Username: name, Role: role, PasswordHash: "x", CreatedAt: now}, nil); err != nil {
			t.Fatal(err)
		}
	}
	c := &credentials{local: kind == "local", token: "lw_" + name + strings.Repeat("1", 30), cookie: "cookie-" + name}
	if err := e.eng.Identity().SignIn(e.sc, name, groups, store.Profile{}, auth.Hash(c.cookie), now, now+3600_000, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.Identity().CreateToken(e.sc, store.APIToken{ID: "tok_" + name, Name: "t", User: name, CreatedAt: now, ExpiresAt: now + 86400_000}, auth.Hash(c.token)); err != nil {
		t.Fatal(err)
	}
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	if c.key, err = ssh.NewPublicKey(pub); err != nil {
		t.Fatal(err)
	}
	k, err := e.h.Keys.Add(store.WithScope(t.Context(), e.sc), sshkeys.NewKey{Kind: sshkeys.User, Owner: name, Name: "k", PublicKey: string(ssh.MarshalAuthorizedKey(c.key)),
		Groups: groups, CreatedBy: name, ExpiresAt: time.Now().Add(time.Hour), Now: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	c.keyID = k.ID
	e.cred[name] = c
	return c
}

// admin is what each credential is asked: an administrator's call, the roughest probe. It reports what the credential
// is allowed, never why.
type probe struct {
	name         string
	providerOnly bool // a built-in account has no provider access token; its MCP calls use its API tokens
	run          func(t *testing.T, e *accessEnv, c *credentials, user string) bool
}

func (e *accessEnv) call(t *testing.T, header, value string) int {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.srv.URL+"/api/v1/admin/tokens", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "live.test" // the address of the default Organization
	req.Header.Set(header, value)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

var probes = []probe{
	{"API token", false, func(t *testing.T, e *accessEnv, c *credentials, _ string) bool {
		return e.call(t, "Authorization", "Bearer "+c.token) == http.StatusOK
	}},
	{"browser session", false, func(t *testing.T, e *accessEnv, c *credentials, _ string) bool {
		return e.call(t, "Cookie", sessionCookie+"="+c.cookie) == http.StatusOK
	}},
	{"SSH key", false, func(t *testing.T, e *accessEnv, c *credentials, _ string) bool {
		id, err := sshHandler{e.api}.Authenticate(gitssh.WithUser(t.Context(), "git"), c.key, "")
		if err != nil {
			return false
		}
		d, ok := id.Data.(sshCaller)
		return ok && d.id != nil && e.api.authorize(d.id, auth.Administer, "")
	}},
	{"MCP (provider access token)", true, func(t *testing.T, e *accessEnv, _ *credentials, user string) bool {

		// The provider's own token vouches for the person; what Launchway adds is whether they are still a person here.
		id, err := e.api.oauthPerson(&auth.Claims{Username: user}, "c")
		if id != nil {
			id.base = e.sc // /mcp sets it from the request's Organization
		}
		return err == nil && id != nil && e.api.authorize(id, auth.Administer, "")
	}},
}

func (e *accessEnv) wantAll(t *testing.T, user, when string, want bool) {
	t.Helper()
	for _, p := range probes {
		if p.providerOnly && e.cred[user].local {
			continue
		}
		if got := p.run(t, e, e.cred[user], user); got != want {
			t.Errorf("%s: %s of %s is allowed %v; want %v", when, p.name, user, got, want)
		}
	}
}

func TestEveryCredentialOfAnAdministratorWorksBeforeAnythingChanges(t *testing.T) {
	e := newAccessEnv(t)
	for _, kind := range []string{"local", "provider"} {
		e.person(t, "adm-"+kind, kind, "admin")
		e.wantAll(t, "adm-"+kind, "before any change ("+kind+")", true)
	}
}

// X1: switching an account off ends everything that acts as that person.
func TestDisablingAnAccountStopsEveryCredential(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "lou", "local", "admin")
	e.wantAll(t, "lou", "before", true)
	if err := e.eng.SetLocalDisabled("lou", true); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "lou", "after the account was disabled", false)

	// Re-enabling does not bring anything back: the token and the key are gone and must be made again, and the
	// sessions ended when the account was disabled.
	if err := e.eng.SetLocalDisabled("lou", false); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "lou", "after the account was enabled again", false)
	if toks, _ := e.eng.TokenList("lou"); len(toks) != 0 {
		t.Errorf("tokens survived a disable: %d", len(toks))
	}
	if ks, _ := e.h.Keys.List(store.WithScope(t.Context(), e.sc), sshkeys.User, "lou"); len(ks) != 0 {
		t.Errorf("SSH keys survived a disable: %d", len(ks))
	}
}

func TestDeletingAnAccountStopsEveryCredential(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "dee", "local", "admin")
	if err := e.eng.DeleteLocalAccount("dee"); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "dee", "after the account was deleted", false)
	// A new account of the same name starts with nothing of the old one's.
	if err := e.eng.Identity().CreateLocalAccount(e.sc, &store.LocalAccount{Username: "dee", Role: "viewer", PasswordHash: "x"}, nil); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "dee", "for a new account of the same name", false)
	if toks, _ := e.eng.TokenList("dee"); len(toks) != 0 {
		t.Errorf("a deleted account's tokens survived: %d", len(toks))
	}
}

// X2: a role change, down or up, reaches live sessions, tokens and keys on the next request.
func TestLoweringAndRaisingARoleReachesEveryCredential(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "rho", "local", "admin")
	e.wantAll(t, "rho", "before", true)
	if err := e.eng.SetLocalRole("rho", "viewer"); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "rho", "after the role was lowered to viewer", false)
	if err := e.eng.SetLocalRole("rho", "admin"); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "rho", "after the role was raised again", true)
}

// A token never exceeds its owner's current rights, and a token's own role cap still applies.
func TestATokenNeverExceedsItsOwnersCurrentRights(t *testing.T) {
	e := newAccessEnv(t)
	c := e.person(t, "tia", "local", "viewer")
	if got := e.call(t, "Authorization", "Bearer "+c.token); got == http.StatusOK {
		t.Fatalf("a viewer's token reached an administrator's route: %d", got)
	}
	if err := e.eng.SetLocalRole("tia", "admin"); err != nil {
		t.Fatal(err)
	}
	if got := e.call(t, "Authorization", "Bearer "+c.token); got != http.StatusOK {
		t.Errorf("the raised role did not reach the token: %d", got)
	}
}

// X3, as far as Launchway can act on it: a person signed in through a provider is switched off by their membership
// (set by the administrator or, later, by a provider's deprovisioning); their groups are the provider's as of the last
// sign-in, and what remains open is told in the report.
func TestSwitchingOffAProviderPersonStopsEveryCredential(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "pat", "provider", "")
	e.wantAll(t, "pat", "before", true)
	if _, err := e.eng.StoreEnv().DB.Exec(`UPDATE memberships SET state = 'disabled' WHERE handle = ?`, "pat"); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "pat", "after the membership was disabled", false)
	if _, err := e.eng.StoreEnv().DB.Exec(`UPDATE memberships SET state = 'active' WHERE handle = ?`, "pat"); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "pat", "after the membership was active again", true) // a provider person's credentials are the provider's to withdraw
}

// A provider person whose name is a built-in account's does not get that account's role from the provider's token.
func TestAProviderTokenOfALocalNameIsNotTheLocalAccount(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "sam", "local", "admin")
	id, err := e.api.oauthPerson(&auth.Claims{Username: "sam", Groups: []string{"staff"}}, "c")
	if err != nil || id == nil {
		t.Fatal(id, err)
	}
	id.base = e.sc
	if e.api.authorize(id, auth.Administer, "") {
		t.Error("a provider's person took the role of a built-in account of the same name")
	}
}

// A person of the identity provider can never carry a built-in role: not by a sign-in that claims one, and not by
// choosing a built-in account's name.
func TestAProviderPersonNeverHoldsABuiltInRole(t *testing.T) {
	e := newAccessEnv(t)
	now := time.Now().UnixMilli()
	err := e.eng.Identity().SignIn(e.sc, "ghost", []string{auth.LocalGroup(auth.Admin)}, store.Profile{}, "h", now, now+1000, 0)
	if !errors.Is(err, engine.ErrNameTaken) {
		t.Errorf("a sign-in claiming a built-in role with no account: %v", err)
	}
	e.person(t, "sam", "local", "admin")
	err = e.eng.Identity().SignIn(e.sc, "sam", []string{"staff"}, store.Profile{}, "h2", now, now+1000, 0)
	if !errors.Is(err, engine.ErrNameTaken) {
		t.Errorf("the provider signed in a person named like a built-in account: %v", err)
	}
	// Nothing was written for them: the account's own sessions and groups are as they were.
	e.wantAll(t, "sam", "after the refused sign-in", true)
	// The other way round: a built-in account cannot take a provider person's name.
	if err := e.eng.Identity().SignIn(e.sc, "pia", []string{"staff"}, store.Profile{}, "h3", now, now+1000, 0); err != nil {
		t.Fatal(err)
	}
	err = e.eng.Identity().CreateLocalAccount(e.sc, &store.LocalAccount{Username: "pia", Role: "admin", PasswordHash: "x", CreatedAt: now}, nil)
	if !errors.Is(err, engine.ErrNameTaken) {
		t.Errorf("a built-in account took a provider person's name: %v", err)
	}
}

// A clash that exists already (a provider person recorded under a built-in account's name, from before such sign-ins
// were refused) does not give the provider person the account's role through a session, a token or an SSH key.
func TestAnExistingClashGivesTheProviderPersonNoBuiltInRole(t *testing.T) {
	e := newAccessEnv(t)
	c := e.person(t, "sam", "local", "admin")
	e.wantAll(t, "sam", "before the clash", true)
	// The provider's sign-in as it was recorded then: the groups of the last sign-in are the provider's.
	if _, err := e.eng.StoreEnv().DB.Exec(`UPDATE users SET group_list = '["staff"]' WHERE username = ?`, "sam"); err != nil {
		t.Fatal(err)
	}
	for _, p := range probes {
		if p.providerOnly {
			continue
		}
		if p.run(t, e, c, "sam") {
			t.Errorf("%s of a provider person named like a built-in account has its role", p.name)
		}
	}
}

// The administrator's own screens: disabling and deleting a person through the API ends their API tokens at once, says
// so in the audit trail, and enabling again brings nothing back.
func TestDisablingThroughTheAPIRevokesTokensAndSaysSo(t *testing.T) {
	e := setupLocal(t, nil)
	admin := newBrowser(t)
	e.setUpAdmin(t, admin, "ada")
	st, inv := e.post(admin, "/api/v1/users", map[string]string{"username": "vic", "role": "viewer", "display_name": "Vic"})
	if st != 200 {
		t.Fatalf("invite: %d %v", st, inv)
	}
	vic := newBrowser(t)
	_, begin := e.post(vic, "/api/v1/auth/link/begin", map[string]string{"token": strings.TrimPrefix(inv["path"].(string), "/accept?token="), "password": goodPassword})
	if st, out := e.post(vic, "/api/v1/auth/link/complete", map[string]string{"pending": begin["pending"].(string)}); st != 200 {
		t.Fatalf("accept: %d %v", st, out)
	}
	st, made := e.post(vic, "/api/v1/tokens", map[string]any{"name": "laptop", "days": 30})
	if st != 201 && st != 200 {
		t.Fatalf("a token: %d %v", st, made)
	}
	tok, _ := made["token"].(string)
	me := func() int {
		r := newBrowser(t).do(http.MethodGet, e.srv.URL+"/api/v1/me", "", "Authorization", "Bearer "+tok)
		return r.status
	}
	if tok == "" || me() != 200 {
		t.Fatalf("the token does not work to begin with: %q %d", tok, me())
	}
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/users/vic", `{"disabled":true}`); r.status != 200 {
		t.Fatalf("disable: %d %s", r.status, r.body)
	}
	if got := me(); got != 401 {
		t.Errorf("the token of a disabled account answers %d", got)
	}
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/users/vic", `{"disabled":false}`); r.status != 200 {
		t.Fatalf("enable: %d %s", r.status, r.body)
	}
	if got := me(); got != 401 {
		t.Errorf("enabling the account brought its token back: %d", got)
	}
	if !auditActions(t, e.eng)["user.credentials_revoked"] {
		t.Error("revoking a person's tokens with their account is not in the audit trail")
	}
}

// The group a built-in account's role carries is the one the policy reads.
func TestAccountRoleGroupIsTheLocalGroup(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "gus", "local", "admin")
	for _, r := range []auth.Role{auth.Admin, auth.Operator, auth.Viewer} {
		if err := e.eng.SetLocalRole("gus", r.String()); err != nil {
			t.Fatal(err)
		}
		g, err := e.eng.LiveGroupsIn(e.sc, "gus", nil, false)
		if err != nil || len(g) != 1 || g[0] != auth.LocalGroup(r) {
			t.Errorf("role %s: groups %v %v; want %s", r, g, err, auth.LocalGroup(r))
		}
	}
	if err := e.eng.SetLocalDisabled("gus", true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.LiveGroupsIn(e.sc, "gus", nil, false); !errors.Is(err, engine.ErrAccountOff) {
		t.Errorf("a disabled account has groups: %v", err)
	}
}
