package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/forge/gitssh"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The attacks of the second security review, kept as regression tests. Each tried to give a person of the identity
// provider the role of a built-in account of the same name, or to slip past a check made only at one door.

func engineAuditFilterTokenCreate() engine.AuditFilter {
	return engine.AuditFilter{Action: "token.create", Limit: 100}
}

func newKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	k, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func (e *accessEnv) addKeyAs(t *testing.T, id *identity, k ssh.PublicKey) *httptest.ResponseRecorder {
	t.Helper()
	body := `{"name":"mine","public_key":"` + strings.TrimSpace(string(ssh.MarshalAuthorizedKey(k))) + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/user/ssh-keys", strings.NewReader(body))
	req = req.WithContext(store.WithScope(context.WithValue(req.Context(), identityKey, id), e.sc))
	w := httptest.NewRecorder()
	e.api.addMyKey(w, req)
	return w
}

// R2-1: a provider person named like a built-in admin, arriving by the OAuth/MCP bearer path (no sign-in), is refused,
// so they can never register an SSH key under the name and use it over SSH.
func TestReview2OAuthPersonNamedLikeABuiltInAccountIsRefused(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "sam", "local", "admin")
	id, err := e.api.oauthPerson(&auth.Claims{Username: "sam", Groups: []string{"staff"}}, "c")
	if id != nil || !errorsIs(err, engine.ErrNameTaken) {
		t.Fatalf("the provider's person named like a built-in account was let in: %+v %v", id, err)
	}
	// Whatever an attacker holds, a key registered by the built-in account's own session is the account's, and one made by
	// a provider's identity under that name does not exist to the account (and is never accepted over SSH).
	k := newKey(t)
	forged := &identity{User: "sam", Via: viaOAuth, source: store.SourceProvider, base: e.sc}
	if w := e.addKeyAs(t, forged, k); w.Code == http.StatusCreated {
		sid, err := sshHandler{e.api}.Authenticate(gitssh.WithUser(t.Context(), "git"), k, "")
		if err == nil {
			d, _ := sid.Data.(sshCaller)
			if d.id != nil && e.api.authorize(d.id, auth.Administer, "") {
				t.Errorf("ESCALATION: a key registered with the provider's source acts as built-in admin sam (%v)", d.id.Groups)
			}
		}
	}
}

// R2-2: a provider's credential of the clash era (source provider, or not sorted) is refused for a name a built-in
// account holds, before and after the account signs in locally.
func TestReview2ProviderCredentialsOfAClashingNameStayRefused(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "sam", "local", "admin")
	now := time.Now().UnixMilli()
	for i, src := range []string{store.SourceProvider, ""} {
		tok := "lw_clash" + string(rune('a'+i)) + strings.Repeat("2", 30)
		if err := e.eng.Identity().CreateToken(e.sc, store.APIToken{ID: "tok_clash" + string(rune('a'+i)), Name: "p" + string(rune('a'+i)), User: "sam", CreatedAt: now, ExpiresAt: now + 86400_000, Source: src}, auth.Hash(tok)); err != nil {
			t.Fatal(err)
		}
		if e.call(t, "Authorization", "Bearer "+tok) == http.StatusOK {
			t.Fatalf("a token with source %q is admin before the account signs in", src)
		}
		if err := e.eng.Identity().SignInBuiltIn(e.sc, "sam", []string{auth.LocalGroup(auth.Admin)}, store.Profile{}, auth.Hash("again"+src), 1, 1<<50, 0); err != nil {
			t.Fatal(err)
		}
		if e.call(t, "Authorization", "Bearer "+tok) == http.StatusOK {
			t.Errorf("ESCALATION: a token with source %q is admin once the account signs in locally", src)
		}
	}
	// The account's own token still works.
	if e.call(t, "Authorization", "Bearer "+e.cred["sam"].token) != http.StatusOK {
		t.Error("the built-in account's own token is refused")
	}
}

// R2-3: a built-in account whose users row has no built-in group (an old row, or none at all) still has its role through
// the credentials it made itself: the source of the credential, not the row, says whose it is.
func TestReview2BuiltInAccountKeepsItsRoleWhateverTheRowSays(t *testing.T) {
	e := newAccessEnv(t)
	c := e.person(t, "root", "local", "admin")
	for _, stmt := range []string{`UPDATE users SET group_list = '[]' WHERE username = 'root'`, `DELETE FROM users WHERE username = 'root'`} {
		if _, err := e.eng.StoreEnv().DB.Exec(stmt); err != nil {
			t.Fatal(err)
		}
		if got := e.call(t, "Authorization", "Bearer "+c.token); got != http.StatusOK {
			t.Errorf("after %q the built-in account's token answers %d", stmt, got)
		}
	}
}

// R2-4: the tokens a person made for a service account, through the real endpoint, are found when they leave.
func TestReview2MintedByFindsRealServiceTokens(t *testing.T) {
	e, _ := hostedEnv(t, envOpts{})
	ada := e.signIn(t, "ada")
	base := e.srv.URL
	if r := ada.do("POST", base+"/api/v1/service-accounts", `{"name":"gitops","role":"operator"}`); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	if r := ada.do("POST", base+"/api/v1/service-accounts/gitops/tokens", `{"name":"deploy-bot"}`); r.status != 201 {
		t.Fatalf("%d %s", r.status, r.body)
	}
	got := e.api.mintedBy(httptest.NewRequest("GET", "/", nil), "ada")
	if len(got) == 0 || !strings.Contains(strings.Join(got, ";"), "deploy-bot") || !strings.Contains(strings.Join(got, ";"), "service:gitops") {
		t.Errorf("mintedBy(ada) after ada minted a service token: %v", got)
	}
	toks, err := e.eng.MintedBy(e.eng.LiveScope(), "ada")
	if err != nil || len(toks) != 1 || toks[0].Name != "deploy-bot" {
		t.Errorf("the token's own record of its minter: %+v %v", toks, err)
	}
}

// R2-5: an installation with no built-in administrator (administrators come from the identity provider) can disable and
// delete a built-in viewer.
func TestReview2NoBuiltInAdminCanStillDisableAViewer(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "vic", "local", "viewer")
	e.person(t, "wes", "local", "viewer")
	if err := e.eng.SetLocalDisabled("vic", true, store.KeepAnAdmin()); err != nil {
		t.Errorf("disabling a viewer with no built-in administrator: %v", err)
	}
	if err := e.eng.DeleteLocalAccount("wes", store.KeepAnAdmin()); err != nil {
		t.Errorf("deleting a viewer with no built-in administrator: %v", err)
	}
}

// An administrator who never accepted the invitation, or is locked out, is not the one the last-administrator rule keeps.
func TestReview2OnlyUsableAdministratorsAreKept(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "ann", "local", "admin")
	now := time.Now().UnixMilli()
	if err := e.eng.Identity().CreateLocalAccount(e.sc, &store.LocalAccount{Username: "inv", Role: "admin", CreatedAt: now}, nil); err != nil { // no password: never accepted
		t.Fatal(err)
	}
	if err := e.eng.SetLocalDisabled("ann", true, store.KeepAnAdmin()); err == nil {
		t.Error("the only administrator who can sign in was disabled because an unaccepted invitation counts as one")
	}
	if a, _ := e.eng.LocalAccountByName("ann"); a.Disabled {
		t.Error("the refused change was kept")
	}
}

// R2-6: a provider person who only ever used MCP and registered an SSH key cannot have a built-in account made under
// their name afterwards.
func TestReview2KeyBeforeAccountBlocksTheAccount(t *testing.T) {
	e := newAccessEnv(t)
	id, err := e.api.oauthPerson(&auth.Claims{Username: "zed", Groups: []string{"staff"}}, "c")
	if err != nil || id == nil {
		t.Fatal(id, err)
	}
	id.base = e.sc
	k := newKey(t)
	if w := e.addKeyAs(t, id, k); w.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	err = e.eng.Identity().CreateLocalAccount(e.sc, &store.LocalAccount{Username: "zed", Role: "admin", PasswordHash: "x"}, nil)
	if !errorsIs(err, engine.ErrNameTaken) {
		t.Fatalf("a built-in account was made under a name that holds a provider person's SSH key: %v", err)
	}
}

// A provider person cannot see or end a built-in account's keys and tokens of the same name, and one with a reserved name
// is refused.
func TestReview2OwnCredentialsAreOfOwnSource(t *testing.T) {
	e := newAccessEnv(t)
	c := e.person(t, "sam", "local", "admin")
	prov := &identity{User: "sam", Via: viaSession, source: store.SourceProvider, base: e.sc}
	loc := &identity{User: "sam", Via: viaSession, source: store.SourceLocal, base: e.sc}
	toks, _ := e.eng.TokenList("sam")
	if got := ownTokens(toks, prov); len(got) != 0 {
		t.Errorf("a provider identity lists the built-in account's tokens: %v", got)
	}
	if got := ownTokens(toks, loc); len(got) != 1 {
		t.Errorf("the account does not list its own token: %v", got)
	}
	if _, err := e.eng.RevokeTokenFrom("sam", store.SourceProvider, "tok_sam"); err == nil {
		t.Error("a provider identity revoked the built-in account's token")
	}
	if e.call(t, "Authorization", "Bearer "+c.token) != http.StatusOK {
		t.Error("the account's token was revoked")
	}
	for _, name := range []string{"agent:x", "service:y"} {
		if _, err := e.api.oauthPerson(&auth.Claims{Username: name}, "c"); !errorsIs(err, engine.ErrReservedName) {
			t.Errorf("the provider's person %q was let in: %v", name, err)
		}
		now := time.Now().UnixMilli()
		if err := e.eng.Identity().SignIn(e.sc, name, []string{"staff"}, store.Profile{}, "h"+name, now, now+1000, 0); !errorsIs(err, engine.ErrReservedName) {
			t.Errorf("a sign-in of %q was accepted: %v", name, err)
		}
	}
}

// The provider's callback refuses a person whose name is a built-in account's, says so in words that name the remedy, and
// audits the refusal.
func TestReview2ProviderCallbackRefusesABuiltInName(t *testing.T) {
	e := setupAuth(t, envOpts{})
	if err := e.eng.Identity().CreateLocalAccount(e.eng.LiveScope(), &store.LocalAccount{Username: "ada", Role: "admin", PasswordHash: "x", CreatedAt: 1}, nil); err != nil {
		t.Fatal(err)
	}
	e.idp.SignInAs("ada", testPeople["ada"]...)
	b := newBrowser(t)
	r := b.login(e.srv.URL, "/")
	if r.status != http.StatusFound || !strings.Contains(r.location(), "error=name_taken") {
		t.Fatalf("the callback for a built-in account's name: %d %s", r.status, r.location())
	}
	if r := b.get(e.srv.URL + "/api/v1/me"); r.status != http.StatusUnauthorized {
		t.Errorf("a session was made: %d", r.status)
	}
	es, _ := e.eng.AuditLog(engine.AuditFilter{User: "ada"})
	found := false
	for _, x := range es {
		if x.Outcome == "failed" && strings.Contains(x.Detail, "no rename") && strings.Contains(x.Detail, "another username") {
			found = true
		}
	}
	if !found {
		t.Errorf("the refusal is not in the audit trail with its remedy: %+v", es)
	}
}
