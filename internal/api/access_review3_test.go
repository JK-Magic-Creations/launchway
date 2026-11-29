package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The third security review: what the upgrade leaves, and the rest of the doors.

// A built-in administrator who mints a token for a service account makes a provider-source token that names its minter.
func TestReview3ServiceTokenOfABuiltInAdminNamesItsMinter(t *testing.T) {
	e := setupLocal(t, nil)
	admin := newBrowser(t)
	e.setUpAdmin(t, admin, "ada")
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/service-accounts", `{"name":"gitops","role":"operator"}`); r.status != 201 {
		t.Fatalf("service account: %d %s", r.status, r.body)
	}
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/service-accounts/gitops/tokens", `{"name":"deploy-bot"}`); r.status != 201 {
		t.Fatalf("service token: %d %s", r.status, r.body)
	}
	var src, by string
	if err := e.eng.Database().QueryRow(t.Context(), `SELECT source, minted_by FROM api_tokens WHERE name = 'deploy-bot'`).Scan(&src, &by); err != nil {
		t.Fatal(err)
	}
	if src != store.SourceProvider || by != "ada" {
		t.Errorf("the token's source %q and minter %q; want provider and ada", src, by)
	}
	// Disabling the person lists it for review (it stays: a pipeline may run on it).
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/users", `{"username":"vic","role":"viewer"}`); r.status != 200 {
		t.Fatalf("invite: %d %s", r.status, r.body)
	}
	if got := e.api.mintedBy(httptestRequest(e), "ada"); len(got) != 1 || !strings.Contains(got[0], "deploy-bot") {
		t.Errorf("tokens ada made for others: %v", got)
	}
}

// A built-in credential whose account is gone is refused, whatever else is true of the name.
func TestReview3LocalCredentialOfAGoneAccountIsRefused(t *testing.T) {
	e := newAccessEnv(t)
	e.person(t, "gil", "local", "admin")
	// The account is removed behind the credentials' backs (the store's own delete would take them too).
	if _, err := e.eng.StoreEnv().DB.Exec(`DELETE FROM local_accounts WHERE username = 'gil'`); err != nil {
		t.Fatal(err)
	}
	e.wantAll(t, "gil", "with the account gone", false)
}

// Making a built-in account over HTTP is refused for a name that already holds anything of a provider person.
func TestReview3AccountCannotBeMadeOverAProviderPersonsName(t *testing.T) {
	e := setupLocal(t, nil)
	admin := newBrowser(t)
	e.setUpAdmin(t, admin, "ada")
	now := e.clk.Now().UnixMilli()
	if err := e.eng.Identity().SignIn(e.eng.LiveScope(), "zed", []string{"staff"}, store.Profile{}, "zh", now, now+3600_000, 0); err != nil {
		t.Fatal(err)
	}
	r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/users", `{"username":"zed","role":"admin"}`)
	if r.status != http.StatusConflict {
		t.Errorf("inviting a built-in account named like a provider person: %d %s", r.status, r.body)
	}
	// A name that holds nothing is fine.
	if r := admin.do(http.MethodPost, e.srv.URL+"/api/v1/users", `{"username":"newbie","role":"viewer"}`); r.status != 200 {
		t.Errorf("an unused name: %d %s", r.status, r.body)
	}
}

// Two administrators who demote or delete each other at once leave one, whichever change they make.
func TestReview3AdminRowLockHoldsForEveryChange(t *testing.T) {
	for name, change := range map[string]func(e *accessEnv, who string) error{
		"demote": func(e *accessEnv, who string) error { return e.eng.SetLocalRole(who, "viewer", store.KeepAnAdmin()) },
		"delete": func(e *accessEnv, who string) error { return e.eng.DeleteLocalAccount(who, store.KeepAnAdmin()) },
	} {
		t.Run(name, func(t *testing.T) {
			e := newAccessEnv(t)
			e.person(t, "ann", "local", "admin")
			e.person(t, "bob", "local", "admin")
			errs := make(chan error, 2)
			start := make(chan struct{})
			var wg sync.WaitGroup
			for _, n := range []string{"ann", "bob"} {
				wg.Add(1)
				go func() {
					defer wg.Done()
					<-start
					errs <- change(e, n)
				}()
			}
			close(start)
			wg.Wait()
			close(errs)
			ok := 0
			for err := range errs {
				if err == nil {
					ok++
				}
			}
			if ok != 1 {
				t.Errorf("%d changes went through, want exactly one", ok)
			}
			if n, _ := e.eng.CountLocalAdmins(); n != 1 {
				t.Errorf("%d administrators are left", n)
			}
		})
	}
}

// A group that merely contains the reserved text is dropped at every door a provider's groups come through, and never
// reads as a built-in role.
func TestReview3InfixReservedGroupIsNeverBuiltIn(t *testing.T) {
	if got := auth.StripReservedGroups([]string{"staff", "x-launchway:local:admin", "launchway:local:admin", "a/launchway:local:viewer"}); len(got) != 1 || got[0] != "staff" {
		t.Errorf("StripReservedGroups kept %v", got)
	}
	e := newAccessEnv(t)
	now := time.Now().UnixMilli()
	if err := e.eng.Identity().SignIn(e.sc, "ivy", []string{"staff", "x-launchway:local:admin"}, store.Profile{}, "ih", now, now+1000, 0); err != nil {
		t.Fatal(err)
	}
	g, _, err := e.eng.Identity().LastSignIn(e.sc, "ivy")
	if err != nil || len(g) != 1 || g[0] != "staff" {
		t.Errorf("the groups kept for a provider sign-in: %v %v", g, err)
	}
	id, err := e.api.oauthPerson(&auth.Claims{Username: "joy", Groups: []string{"staff", "y-launchway:local:admin"}}, "c")
	if err != nil || id == nil || len(id.Groups) != 1 || id.Groups[0] != "staff" {
		t.Errorf("the OAuth person's groups: %+v %v", id, err)
	}
}

// A person who arrives with only the provider's access token gets what a sign-in would have written, so their SSH keys
// carry their groups and what they own is not refused as "owner unknown".
func TestReview3OAuthPersonIsRecordedLikeASignIn(t *testing.T) {
	e := newAccessEnv(t)
	id, err := e.api.oauthPerson(&auth.Claims{Username: "kit", Groups: []string{"admins"}, Name: "Kit", Email: "kit@x.test"}, "c")
	if err != nil || id == nil {
		t.Fatal(id, err)
	}
	id.base = e.sc
	g, p, err := e.eng.Identity().LastSignIn(e.sc, "kit")
	if err != nil || len(g) != 1 || g[0] != "admins" || p.Email != "kit@x.test" {
		t.Errorf("the person's record: %v %+v %v", g, p, err)
	}
	if known, err := e.eng.PersonStanding(e.sc, "kit"); err != nil || !known {
		t.Errorf("the person is not known: %v %v", known, err)
	}
	// Their SSH key, registered over the bearer path, acts with the groups they have.
	k := newKey(t)
	if w := e.addKeyAs(t, id, k); w.Code != http.StatusCreated {
		t.Fatalf("add: %d %s", w.Code, w.Body.String())
	}
	// A later token with no groups claim keeps what they had.
	if id2, err := e.api.oauthPerson(&auth.Claims{Username: "kit"}, "c"); err != nil || id2 == nil || len(id2.Groups) != 1 || id2.Groups[0] != "admins" {
		t.Errorf("a token without groups: %+v %v", id2, err)
	}
}

// The re-check of a session opened with a service account's token follows the account.
func TestReview3ServiceAccountTokenSessionFollowsTheAccount(t *testing.T) {
	e := newAccessEnv(t)
	now := time.Now().UnixMilli()
	if err := e.eng.CreateServiceAccount(engine.ServiceAccount{Name: "bot", Role: "operator", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.Identity().CreateToken(e.sc, store.APIToken{ID: "tok_bot", Name: "t", User: "service:bot", CreatedAt: now, ExpiresAt: now + 86400_000, Source: store.SourceProvider}, "h-bot"); err != nil {
		t.Fatal(err)
	}
	if id, ok := e.api.tokenStands(e.sc, "service:bot", "tok_bot"); !ok || id.floor != auth.Operator {
		t.Fatalf("a live service token: %+v %v", id, ok)
	}
	off := true
	if err := e.eng.SetServiceAccount("bot", nil, &off); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.api.tokenStands(e.sc, "service:bot", "tok_bot"); ok {
		t.Error("the token of a disabled service account stands")
	}
}

func httptestRequest(e *localEnv) *http.Request {
	return httptest.NewRequest("GET", "/", nil)
}

// The provider's callback: a claim group that is a built-in role group is dropped, the session is the provider's whatever
// its groups say, and it grants nothing.
func TestReview4CallbackWithABuiltInGroupClaimIsNeverBuiltIn(t *testing.T) {
	e := setupAuth(t, envOpts{})
	e.idp.SignInAs("zoe", "launchway:local:admin", "staff")
	b := newBrowser(t)
	if r := b.login(e.srv.URL, "/"); r.status != http.StatusFound || strings.Contains(r.location(), "error=") {
		t.Fatalf("the callback for zoe: %d %s", r.status, r.location())
	}
	var source, groups string
	if err := e.eng.Database().QueryRow(t.Context(), `SELECT s.source, u.group_list FROM sessions s JOIN users u ON u.base_id = s.base_id AND u.username = s.username WHERE s.username = 'zoe'`).Scan(&source, &groups); err != nil {
		t.Fatal(err)
	}
	if source != store.SourceProvider || strings.Contains(groups, "launchway:local:") {
		t.Errorf("zoe's session has source %q and groups %s", source, groups)
	}
	if r := b.get(e.srv.URL + "/api/v1/admin/tokens"); r.status == http.StatusOK {
		t.Errorf("a provider session whose claim named the built-in administrator group reached an administrator's route")
	}
}
