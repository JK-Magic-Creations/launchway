package api

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/deploy/argocd"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/work"
	"net/http"
	"net/http/httptest"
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
	signIn := e.eng.Identity().SignIn
	if kind == "local" {
		signIn = e.eng.Identity().SignInBuiltIn
	}
	if err := signIn(e.sc, name, groups, store.Profile{}, auth.Hash(c.cookie), now, now+3600_000, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.Identity().CreateToken(e.sc, store.APIToken{ID: "tok_" + name, Name: "t", User: name, CreatedAt: now, ExpiresAt: now + 86400_000, Source: sourceOf(kind)}, auth.Hash(c.token)); err != nil {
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
		Groups: groups, Source: sourceOf(kind), CreatedBy: name, ExpiresAt: time.Now().Add(time.Hour), Now: time.Now()})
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
	if id != nil || !errors.Is(err, engine.ErrNameTaken) {
		t.Errorf("a provider's person took the name of a built-in account: %+v %v", id, err)
	}
}

// A person of the identity provider can never carry a built-in role: not by a sign-in that claims one, and not by
// choosing a built-in account's name.
func TestAProviderPersonNeverHoldsABuiltInRole(t *testing.T) {
	e := newAccessEnv(t)
	now := time.Now().UnixMilli()
	err := e.eng.Identity().SignInBuiltIn(e.sc, "ghost", []string{auth.LocalGroup(auth.Admin)}, store.Profile{}, "h", now, now+1000, 0)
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

// A clash that exists already (credentials a provider person made under a built-in account's name, from before such
// sign-ins were refused) gives the provider person nothing. The rows are planted as an older server leaves them, with no
// source ("not built-in", whatever the upgrade made of the rows that existed), and are refused while the account's own
// credentials are untouched.
func TestAnExistingClashGivesTheProviderPersonNoBuiltInRole(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "sam", "local", "admin")
	now := time.Now().UnixMilli()
	if _, err := e.eng.StoreEnv().DB.Exec(`INSERT INTO sessions(base_id, id_hash, username, created_at, last_seen, expires_at) VALUES(?,?,?,?,?,?)`,
		string(e.sc.ID()), auth.Hash("pcookie"), "sam", now, now, now+3600_000); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.StoreEnv().DB.Exec(`INSERT INTO api_tokens(base_id, id, hash, username, name, created_at, expires_at) VALUES(?,?,?,?,?,?,?)`,
		string(e.sc.ID()), "tok_p", auth.Hash("lw_ptok"+strings.Repeat("3", 30)), "sam", "p", now, now+86400_000); err != nil {
		t.Fatal(err)
	}
	k := newKey(t)
	if _, err := e.eng.StoreEnv().DB.Exec(`INSERT INTO ssh_keys(base_id, id, kind, owner, name, key_type, public, fingerprint, groups, created_at, expires_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
		string(e.sc.ID()), "key_p", "user", "sam", "pk", "ssh-ed25519", string(ssh.MarshalAuthorizedKey(k)), ssh.FingerprintSHA256(k), `["staff"]`, now, now+3600_000); err != nil {
		t.Fatal(err)
	}
	if e.call(t, "Cookie", sessionCookie+"=pcookie") == http.StatusOK {
		t.Error("an unsorted session under a built-in account's name has its role")
	}
	if e.call(t, "Authorization", "Bearer lw_ptok"+strings.Repeat("3", 30)) == http.StatusOK {
		t.Error("an unsorted token under a built-in account's name has its role")
	}
	if _, err := (sshHandler{e.api}).Authenticate(gitssh.WithUser(t.Context(), "git"), k, ""); err == nil {
		t.Error("an unsorted SSH key under a built-in account's name is accepted")
	}
	// The account's own credentials are untouched.
	e.wantAll(t, "sam", "the account's own", true)
	// The administrator is told, and can delete what is refused (and only that).
	refused, err := e.eng.RefusedCredentials(e.sc, "sam")
	if err != nil || len(refused) != 3 {
		t.Fatalf("refused credentials: %v %v", refused, err)
	}
	gone, err := e.eng.DeleteRefusedCredentials(e.sc, "sam")
	if err != nil || len(gone.Tokens) != 1 || len(gone.Keys) != 1 || gone.Sessions != 1 {
		t.Errorf("deleting them: %+v %v", gone, err)
	}
	e.wantAll(t, "sam", "after the refused ones were deleted", true)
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
		g, err := e.eng.LiveGroupsIn(e.sc, "gus", nil, store.SourceLocal)
		if err != nil || len(g) != 1 || g[0] != auth.LocalGroup(r) {
			t.Errorf("role %s: groups %v %v; want %s", r, g, err, auth.LocalGroup(r))
		}
	}
	if err := e.eng.SetLocalDisabled("gus", true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.LiveGroupsIn(e.sc, "gus", nil, store.SourceLocal); !errors.Is(err, engine.ErrAccountOff) {
		t.Errorf("a disabled account has groups: %v", err)
	}
}

// An agent acts for the person who owns it: with their account off its token is refused, and switching a person off
// switches off the agents they own.
func TestAnAgentOfASwitchedOffPersonIsRefused(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "lou", "local", "admin")
	owner := work.Caller{Actor: work.Actor{Name: "lou", Kind: work.KindPerson, Via: "api"}, Maintain: func(work.Scope) bool { return true }}
	_, tok, err := e.api.work().CreateAgent(store.WithScope(t.Context(), e.sc), owner, work.NewAgent{Name: "bot", Projects: []string{"web"}, Scope: work.Scope{Kind: work.ScopeInstallation}, Concurrency: 1, PerDay: 1})
	if err != nil {
		t.Fatal(err)
	}
	ask := func() *identity {
		req := httptest.NewRequest("GET", "/", nil).WithContext(store.WithScope(t.Context(), e.sc))
		id, err := e.api.agentIdentity(req, tok, false)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	if ask() == nil {
		t.Fatal("the agent is refused before anything changed")
	}
	var r store.Revoked
	if err := e.eng.SetLocalDisabled("lou", true, store.Reporting(&r)); err != nil {
		t.Fatal(err)
	}
	if len(r.Agents) != 1 || r.Agents[0] != "bot" {
		t.Errorf("agents switched off with their owner: %v", r.Agents)
	}
	if ask() != nil {
		t.Error("the token of an agent whose owner is switched off works")
	}
	// Even an agent somebody switched on again is refused while its owner is off, and when its owner is gone.
	on := func() {
		if _, err := e.eng.StoreEnv().DB.Exec(`UPDATE work_agents SET disabled = 0 WHERE name = 'bot'`); err != nil {
			t.Fatal(err)
		}
	}
	on()
	if ask() != nil {
		t.Error("the owner is off, but the agent's token works")
	}
	if err := e.eng.SetLocalDisabled("lou", false); err != nil {
		t.Fatal(err)
	}
	if ask() == nil {
		t.Error("an agent switched on by an administrator is refused although its owner is back")
	}
	if err := e.eng.DeleteLocalAccount("lou"); err != nil {
		t.Fatal(err)
	}
	on()
	if ask() != nil {
		t.Error("the token of an agent whose owner was deleted works")
	}
}

// The revocation says, from what the database deleted, exactly what went.
func TestRevokingReportsWhatTheDatabaseDeleted(t *testing.T) {
	e := newAccessEnv(t)
	c := e.person(t, "lou", "local", "admin")
	now := time.Now().UnixMilli()
	if _, _, err := e.eng.CreateJoinToken(engine.JoinTokenSpec{Pool: "default", MaxUses: 5}, "lou"); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.Identity().CreateLink(e.sc, store.Link{Hash: "lh", Username: "lou", Kind: "reset", CreatedAt: now, ExpiresAt: now + 3600_000}); err != nil {
		t.Fatal(err)
	}
	var r store.Revoked
	if err := e.eng.SetLocalDisabled("lou", true, store.Reporting(&r)); err != nil {
		t.Fatal(err)
	}
	if len(r.Tokens) != 1 || r.Tokens[0].ID != "tok_lou" || r.Tokens[0].Name != "t" || r.Tokens[0].ExpiresAt == 0 {
		t.Errorf("tokens: %+v", r.Tokens)
	}
	if len(r.Keys) != 1 || r.Keys[0].Name != "k" || r.Keys[0].Fingerprint != ssh.FingerprintSHA256(c.key) {
		t.Errorf("keys: %+v", r.Keys)
	}
	if r.Links != 1 || len(r.JoinTokens) != 1 || r.JoinTokens[0].Pool != "default" {
		t.Errorf("links %d, join tokens %+v", r.Links, r.JoinTokens)
	}
	if jts, _ := e.eng.JoinTokens(); len(jts) != 1 || jts[0].RevokedAt == 0 {
		t.Errorf("the join token is still usable: %+v", jts)
	}
	if _, err := e.eng.Identity().LinkByHash(e.sc, "lh", now); err == nil {
		t.Error("an unused link of a disabled account survived")
	}
	// Nothing in the report is a secret: it holds ids and names, never the token's value or hash.
	if strings.Contains(fmt.Sprint(r), auth.Hash(c.token)) || strings.Contains(fmt.Sprint(r), c.token) {
		t.Error("the report holds a token's secret")
	}
}

// Two administrators who disable each other at once cannot leave the Organization with none.
func TestTwoAdministratorsCannotDisableEachOther(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "ann", "local", "admin")
	e.person(t, "bob", "local", "admin")
	errs := make(chan error, 2)
	start := make(chan struct{})
	for _, n := range []string{"ann", "bob"} {
		go func() {
			<-start
			errs <- e.eng.SetLocalDisabled(n, true, store.KeepAnAdmin())
		}()
	}
	close(start)
	var refused, ok int
	for range 2 {
		switch err := <-errs; {
		case err == nil:
			ok++
		case errors.Is(err, store.ErrLastAdmin):
			refused++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || refused != 1 {
		t.Errorf("%d changes went through and %d were refused; want one each", ok, refused)
	}
	if n, _ := e.eng.CountLocalAdmins(); n != 1 {
		t.Errorf("%d administrators are left", n)
	}
	// Demoting the one that is left is refused too, and the refusal changes nothing.
	left := "ann"
	if a, _ := e.eng.LocalAccountByName("ann"); a.Disabled {
		left = "bob"
	}
	if err := e.eng.SetLocalRole(left, "viewer", store.KeepAnAdmin()); !errors.Is(err, store.ErrLastAdmin) {
		t.Errorf("demoting the last administrator: %v", err)
	}
	if a, _ := e.eng.LocalAccountByName(left); a.Role != "admin" {
		t.Error("a refused change was kept")
	}
	if err := e.eng.DeleteLocalAccount(left, store.KeepAnAdmin()); !errors.Is(err, store.ErrLastAdmin) {
		t.Errorf("deleting the last administrator: %v", err)
	}
	if _, err := e.eng.LocalAccountByName(left); err != nil {
		t.Error("a refused delete was kept")
	}
}

// A token that opened a session holds while it is there and its owner's account is on.
func TestATokenSessionEndsWithItsTokenAndItsOwner(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "lou", "local", "admin")
	if _, ok := e.api.tokenStands(e.sc, "lou", "tok_lou"); !ok {
		t.Fatal("a live token does not stand")
	}
	if _, ok := e.api.tokenStands(e.sc, "lou", "tok_other"); ok {
		t.Error("a token that is not there stands")
	}
	if err := e.eng.SetLocalRole("lou", "viewer"); err != nil {
		t.Fatal(err)
	}
	if id, ok := e.api.tokenStands(e.sc, "lou", "tok_lou"); !ok || len(id.Groups) != 1 || id.Groups[0] != auth.LocalGroup(auth.Viewer) {
		t.Errorf("after a demotion: %+v %v", id, ok)
	}
	if err := e.eng.SetLocalDisabled("lou", true); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.api.tokenStands(e.sc, "lou", "tok_lou"); ok {
		t.Error("the token of a disabled account stands")
	}
}

// An invitation or reset link of a switched-off account is not valid, and the audit entry says what was ended and what
// to review.
func TestDisabledAccountsLinksAreDeadAndTheAuditSaysSo(t *testing.T) {
	e := setupLocal(t, nil)
	admin := newBrowser(t)
	e.setUpAdmin(t, admin, "ada")
	st, inv := e.post(admin, "/api/v1/users", map[string]string{"username": "vic", "role": "viewer", "display_name": "Vic"})
	if st != 200 {
		t.Fatalf("invite: %d %v", st, inv)
	}
	link := strings.TrimPrefix(inv["path"].(string), "/accept?token=")
	if err := e.eng.Identity().CreateToken(e.eng.LiveScope(), store.APIToken{ID: "tok_dep", Name: "deploy-bot", User: "service:ci", CreatedAt: 1, ExpiresAt: 1 << 40, Source: store.SourceProvider, MintedBy: "vic"}, "h-dep"); err != nil {
		t.Fatal(err)
	}
	owner := work.Caller{Actor: work.Actor{Name: "vic", Kind: work.KindPerson, Via: "api"}, Maintain: func(work.Scope) bool { return true }}
	if _, _, err := e.api.work().CreateAgent(t.Context(), owner, work.NewAgent{Name: "vicbot", Projects: []string{"web"}, Scope: work.Scope{Kind: work.ScopeInstallation}, Concurrency: 1, PerDay: 1}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.eng.CreateJoinToken(engine.JoinTokenSpec{Pool: "default"}, "vic"); err != nil {
		t.Fatal(err)
	}
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/users/vic", `{"disabled":true}`); r.status != 200 {
		t.Fatalf("disable: %d %s", r.status, r.body)
	}
	if st, out := e.post(newBrowser(t), "/api/v1/auth/link/begin", map[string]string{"token": link, "password": goodPassword}); st != 404 {
		t.Errorf("an invitation of a disabled account was accepted: %d %v", st, out)
	}
	es, _ := e.eng.AuditLog(engine.AuditFilter{Action: "user.credentials_revoked"})
	if len(es) != 1 {
		t.Fatalf("%d credential entries", len(es))
	}
	for _, want := range []string{"vic was disabled", "unused invite or reset links", "runner join tokens revoked", "vicbot", "review and rotate", "deploy-bot"} {
		if !strings.Contains(es[0].Detail, want) {
			t.Errorf("the audit entry %q lacks %q", es[0].Detail, want)
		}
	}
}

func sourceOf(kind string) string {
	if kind == "local" {
		return store.SourceLocal
	}
	return store.SourceProvider
}

// The re-check of a session opened with an API token, itself: it holds while the token is there, its owner's account is
// on and the owner still has the grant, and it applies the token's own role cap.
func TestAnAPITokenSessionIsCheckedAgain(t *testing.T) {
	ie := setupInspectWith(t, argocd.Inspect{Read: true, Exec: true}, false, &echoPods{})
	pol, err := auth.NewPolicy([]auth.Binding{{Group: auth.LocalGroup(auth.Admin), Role: auth.Admin}, {Group: auth.LocalGroup(auth.Viewer), Role: auth.Viewer}})
	if err != nil {
		t.Fatal(err)
	}
	tgt0, err := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	if err != nil {
		t.Fatal(err)
	}
	wp, err := auth.NewWorkloadPolicy([]auth.WorkloadGrant{{User: "lou", Permissions: []string{auth.AccessShell}, Airfields: []string{tgt0.Target}}}, auth.WorkloadLimits{})
	if err != nil {
		t.Fatal(err)
	}
	ie.api.Auth = &Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp})
	now := time.Now().UnixMilli()
	if err := ie.eng2.Identity().CreateLocalAccount(ie.eng2.LiveScope(), &store.LocalAccount{Username: "lou", Role: "admin", PasswordHash: "x", CreatedAt: now}, nil); err != nil {
		t.Fatal(err)
	}
	if err := ie.eng2.Identity().CreateToken(ie.eng2.LiveScope(), store.APIToken{ID: "tok1", Name: "t", User: "lou", CreatedAt: now, ExpiresAt: now + 86400_000, Source: store.SourceLocal}, "h1"); err != nil {
		t.Fatal(err)
	}
	tgt, err := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	if err != nil {
		t.Fatal(err)
	}
	req, _ := json.Marshal(inspect.SessionRequest{Pod: "shop-bbb-1", TTY: true, MaxSeconds: 60, IdleSeconds: 30})
	sid, err := ie.eng2.EnqueueInspect(engine.InspectRequest{Target: tgt, Kind: engine.InspectExec, Params: req, Actor: "lou", Follow: true, SessionLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	ie.eng2.SetSessionAuth(sid, tokenAuth+"tok1")
	info, err := ie.eng2.SessionOf(sid)
	if err != nil {
		t.Fatal(err)
	}
	if !ie.api.sessionGrantHolds(info) {
		t.Fatal("the grant of a live token's session does not hold")
	}
	if err := ie.eng2.SetLocalRole("lou", "viewer"); err != nil {
		t.Fatal(err)
	}
	if ie.api.sessionGrantHolds(info) {
		t.Error("the session of a demoted owner's token still holds")
	}
	if err := ie.eng2.SetLocalRole("lou", "admin"); err != nil {
		t.Fatal(err)
	}
	if !ie.api.sessionGrantHolds(info) {
		t.Fatal("the grant does not hold again after the role is back")
	}
	// A token capped at viewer never reaches what its owner (an administrator) can: the re-check applies the cap.
	if err := ie.eng2.CreateLimitedToken(store.APIToken{ID: "tok2", Name: "capped", User: "lou", CreatedAt: now, ExpiresAt: now + 86400_000, Source: store.SourceLocal, Role: "viewer"}, "h2"); err != nil {
		t.Fatal(err)
	}
	sid2, err := ie.eng2.EnqueueInspect(engine.InspectRequest{Target: tgt, Kind: engine.InspectExec, Params: req, Actor: "lou", Follow: true, SessionLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	ie.eng2.SetSessionAuth(sid2, tokenAuth+"tok2")
	info2, _ := ie.eng2.SessionOf(sid2)
	if ie.api.sessionGrantHolds(info2) {
		t.Error("the re-check ignored the token's own role cap")
	}
	if err := ie.eng2.SetLocalDisabled("lou", true); err != nil {
		t.Fatal(err)
	}
	if ie.api.sessionGrantHolds(info) {
		t.Error("the session of a disabled owner's token still holds")
	}
}

func errorsIs(err, target error) bool { return errors.Is(err, target) }
