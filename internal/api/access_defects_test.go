package api

import (
	"crypto/ed25519"
	"crypto/rand"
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
	c := &credentials{token: "lw_" + name + strings.Repeat("1", 30), cookie: "cookie-" + name}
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
	name string
	run  func(t *testing.T, e *accessEnv, c *credentials, user string) bool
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
	{"API token", func(t *testing.T, e *accessEnv, c *credentials, _ string) bool {
		return e.call(t, "Authorization", "Bearer "+c.token) == http.StatusOK
	}},
	{"browser session", func(t *testing.T, e *accessEnv, c *credentials, _ string) bool {
		return e.call(t, "Cookie", sessionCookie+"="+c.cookie) == http.StatusOK
	}},
	{"SSH key", func(t *testing.T, e *accessEnv, c *credentials, _ string) bool {
		id, err := sshHandler{e.api}.Authenticate(gitssh.WithUser(t.Context(), "git"), c.key, "")
		if err != nil {
			return false
		}
		d, ok := id.Data.(sshCaller)
		return ok && d.id != nil && e.api.authorize(d.id, auth.Administer, "")
	}},
	{"MCP (provider access token)", func(t *testing.T, e *accessEnv, _ *credentials, user string) bool {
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

// A provider's person can never carry a built-in role, even if a row says so (a deleted account's leftover groups).
func TestAProviderPersonNeverHoldsABuiltInRole(t *testing.T) {
	e := newAccessEnv(t)
	now := time.Now().UnixMilli()
	if err := e.eng.Identity().SignIn(e.sc, "ghost", []string{auth.LocalGroup(auth.Admin)}, store.Profile{}, "h", now, now+1000, 0); err != nil {
		t.Fatal(err)
	}
	id, err := e.api.oauthPerson(&auth.Claims{Username: "ghost"}, "c")
	if id != nil {
		id.base = e.sc
	}
	if err != nil || id == nil || e.api.authorize(id, auth.Administer, "") {
		t.Errorf("a person with no built-in account has a built-in role: %+v %v", id, err)
	}
}

var _ = engine.ErrNotFound
