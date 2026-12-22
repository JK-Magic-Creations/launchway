package access_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// tokenAPI is an Organization with its first Owner signed in, on two servers of one installation.
type tokenAPI struct {
	w     *world
	s, o  *server
	scope tenancy.Scope
	owner *browser
}

func newTokenAPI(t *testing.T) *tokenAPI {
	t.Helper()
	w := newWorld(t)
	s, o := w.server(), w.server()
	s.run()
	o.run()
	w.tick(s, o)
	a := webauthntest.New(origin, "launchway.test")
	scope, owner, _ := s.owner("acme", a)
	return &tokenAPI{w: w, s: s, o: o, scope: scope, owner: owner}
}

const orgPath = "/v1/organizations/acme"

// member makes another member of the Organization with the role and a session that has just proved a passkey.
func (f *tokenAPI) member(role string) *browser {
	f.w.t.Helper()
	b := newBrowser("192.0.2.77")
	b.cookies[access.PersonCookie] = f.w.addMember(f.s, f.scope, role)
	return b
}

func bearerOf(text string) []string { return []string{"Authorization", "Bearer " + text} }

// made reads the answer of a making of a token or an account into a map, wanting the status.
func made(t *testing.T, r reply, status int) map[string]any {
	t.Helper()
	if r.status != status {
		t.Fatalf("want %d, got %d %s", status, r.status, r.body)
	}
	var out map[string]any
	if len(r.body) > 0 {
		if err := json.Unmarshal(r.body, &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// token makes a personal token for the browser's member and returns its text and id.
func (f *tokenAPI) token(t *testing.T, b *browser, role string) (string, uuid.UUID) {
	t.Helper()
	got := made(t, f.s.do(b, "POST", orgPath+"/tokens", map[string]any{"name": "laptop", "role": role}), 201)
	return field(t, got, "token"), uuid.MustParse(field(t, got, "id"))
}

// account makes a service account as the Owner and returns its id.
func (f *tokenAPI) account(t *testing.T, name, kind, role string) uuid.UUID {
	t.Helper()
	got := made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts", map[string]any{"name": name, "kind": kind, "role": role}), 201)
	return uuid.MustParse(field(t, got, "id"))
}

// field is the text of a field of an answer.
func field(t *testing.T, got map[string]any, name string) string {
	t.Helper()
	v, ok := got[name].(string)
	if !ok {
		t.Fatalf("no %s in %v", name, got)
	}
	return v
}

func (f *tokenAPI) issued() int { return f.w.ledgerKinds(f.scope)[access.KindTokenIssued] }

// A token never makes a token: the two routes that make one take no bearer token, whatever the token holds, and each handler also
// refuses a call that did not come in by a person's session, whatever the contract says of its route.
func TestATokenNeverMintsAToken(t *testing.T) {
	f := newTokenAPI(t)
	personal, _ := f.token(t, f.owner, "owner")
	acc := f.account(t, "deployer", "service", "maintainer")
	service := field(t, made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "ci"}), 201), "token")
	before := f.issued()
	anon := newBrowser("192.0.2.50")
	for _, text := range []string{personal, service} {
		for _, c := range []struct {
			path string
			body map[string]any
		}{
			{orgPath + "/tokens", map[string]any{"name": "again", "role": "viewer"}},
			{orgPath + "/service-accounts/" + acc.String() + "/tokens", map[string]any{"name": "again"}},
		} {
			if r := f.s.do(anon, "POST", c.path, c.body, bearerOf(text)...); r.status != 403 || r.code(t) != "sign_in_required" {
				t.Errorf("%s with a token: %d %s", c.path, r.status, r.body)
			}
		}
	}
	if f.issued() != before {
		t.Errorf("a token made %d tokens", f.issued()-before)
	}
	for name, p := range map[string]api.Principal{
		"a token":         {ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken},
		"a service":       {ID: uuid.New(), Kind: entry.ActorService, Via: entry.ViaToken},
		"a service named": {ID: uuid.New(), Kind: entry.ActorService, Via: entry.ViaSession},
		"a station":       {ID: uuid.New(), Kind: entry.ActorStation, Via: entry.ViaStation},
	} {
		if err := access.OnlyBySessionForTest(p); err == nil {
			t.Errorf("the handler's own check let in %s", name)
		}
	}
	if err := access.OnlyBySessionForTest(api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaSession}); err != nil {
		t.Errorf("a person's session: %v", err)
	}
}

// A personal token holds no right its maker's own role lacks: a viewer's token is a viewer's at most, an Owner's may be any role.
func TestAPersonalTokenCannotExceedItsMakersRole(t *testing.T) {
	f := newTokenAPI(t)
	viewer := f.member(access.RoleViewer)
	if r := f.s.do(viewer, "POST", orgPath+"/tokens", map[string]any{"name": "big", "role": "developer"}); r.status != 422 || r.code(t) != "unprocessable" {
		t.Errorf("a viewer makes a developer token: %d %s", r.status, r.body)
	}
	if r := f.s.do(viewer, "POST", orgPath+"/tokens", map[string]any{"name": "big", "role": "owner"}); r.status != 422 {
		t.Errorf("a viewer makes an owner token: %d %s", r.status, r.body)
	}
	got := made(t, f.s.do(viewer, "POST", orgPath+"/tokens", map[string]any{"name": "small", "role": "viewer", "expires_in_days": 30}), 201)
	if got["role"] != "viewer" || got["token"] == nil {
		t.Errorf("a viewer's viewer token: %v", got)
	}
	for _, role := range []string{"viewer", "developer", "auditor", "owner"} {
		made(t, f.s.do(f.owner, "POST", orgPath+"/tokens", map[string]any{"name": "mine", "role": role}), 201)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/tokens", map[string]any{"name": "long", "role": "viewer", "expires_in_days": 366}); r.status != 400 {
		t.Errorf("a life over a year: %d %s", r.status, r.body)
	}
}

// A service account is never an Owner or a manager of people, and no more than its maker; its token is no more than the account.
func TestAServiceAccountCannotBeOwnerOrPeopleAdmin(t *testing.T) {
	f := newTokenAPI(t)
	for _, role := range []string{"owner", "people_admin"} {
		if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts", map[string]any{"name": "root", "kind": "service", "role": role}); r.status != 422 {
			t.Errorf("a service account of the role %s: %d %s", role, r.status, r.body)
		}
	}
	acc := f.account(t, "deployer", "service", "developer")
	for _, role := range []string{"owner", "people_admin", "maintainer"} {
		if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "big", "role": role}); r.status != 422 {
			t.Errorf("a token of the role %s for a developer account: %d %s", role, r.status, r.body)
		}
	}
	if got := made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "ci"}), 201); got["role"] != "developer" {
		t.Errorf("the default role of a token: %v", got["role"])
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts", map[string]any{"name": "deployer", "kind": "agent", "role": "viewer"}); r.status != 409 || r.code(t) != "already_exists" {
		t.Errorf("a second account of the name: %d %s", r.status, r.body)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts", map[string]any{"name": "Bad Name", "kind": "service", "role": "viewer"}); r.status != 400 {
		t.Errorf("a name that is no address: %d %s", r.status, r.body)
	}
	// An agent's token lives 30 days at most, a service's 90.
	agent := f.account(t, "reviewer", "agent", "reporter")
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+agent.String()+"/tokens", map[string]any{"name": "x", "expires_in_days": 31}); r.status != 422 {
		t.Errorf("an agent token of 31 days: %d %s", r.status, r.body)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "x", "expires_in_days": 91}); r.status != 400 {
		t.Errorf("a service token of 91 days: %d %s", r.status, r.body)
	}
}

// What a service account's token does is done by the account: the ledger names the actor as a service (an agent for an agent), its
// reference is the account's id, and the token is named too.
func TestAServiceAccountIsAPrincipalOfItsOwn(t *testing.T) {
	f := newTokenAPI(t)
	acc := f.account(t, "deployer", "service", "maintainer")
	made1 := made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "ci"}), 201)
	text, tokenID := field(t, made1, "token"), uuid.MustParse(field(t, made1, "id"))
	anon := newBrowser("192.0.2.51")
	pool := made(t, f.s.do(anon, "POST", orgPath+"/station-pools", map[string]any{"name": "builders"}, bearerOf(text)...), 201)
	var found *entry.Row
	for _, r := range f.w.ledger(f.scope) {
		if r.Kind == access.KindStationPoolCreated {
			found = &r
		}
	}
	if found == nil || found.Actor.Kind != entry.ActorService || found.Actor.Ref != acc || found.Actor.TokenRef != tokenID || found.Actor.Via != entry.ViaToken {
		t.Fatalf("the entry of the pool %v: %+v", pool["id"], found)
	}
	agent := f.account(t, "reviewer", "agent", "maintainer")
	agentText := field(t, made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+agent.String()+"/tokens", map[string]any{"name": "ci"}), 201), "token")
	made(t, f.s.do(anon, "POST", orgPath+"/station-pools", map[string]any{"name": "reviewers"}, bearerOf(agentText)...), 201)
	kinds := map[entry.ActorKind]int{}
	for _, r := range f.w.ledger(f.scope) {
		if r.Kind == access.KindStationPoolCreated {
			kinds[r.Actor.Kind]++
		}
	}
	if kinds[entry.ActorService] != 1 || kinds[entry.ActorAgent] != 1 {
		t.Errorf("the actors of the two pools: %v", kinds)
	}
	// A service account's token cannot read the accounts' tokens as its own, nor list personal ones.
	if r := f.s.do(anon, "GET", orgPath+"/tokens", nil, bearerOf(text)...); r.status != 404 {
		t.Errorf("a service token lists personal tokens: %d %s", r.status, r.body)
	}
}

// A person sees and revokes only their own tokens: another member's token is not found, a repeat of a revoke has no effect, and the
// token is refused on every server within two seconds.
func TestAPersonSeesAndRevokesOnlyTheirOwnTokens(t *testing.T) {
	f := newTokenAPI(t)
	other := f.member(access.RoleOwner)
	mine, mineID := f.token(t, f.owner, "viewer")
	_, theirID := f.token(t, other, "viewer")
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(f.s.do(f.owner, "GET", orgPath+"/tokens", nil).body, &page); err != nil || len(page.Items) != 1 || page.Items[0]["id"] != mineID.String() {
		t.Fatalf("my tokens: %v %+v", err, page)
	}
	if page.Items[0]["state"] != "live" || strings.Contains(string(f.s.do(f.owner, "GET", orgPath+"/tokens", nil).body), mine) {
		t.Errorf("the list of my tokens: %+v", page.Items[0])
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/tokens/"+theirID.String()+"/revoke", map[string]any{}); r.status != 404 {
		t.Errorf("revoking another member's token: %d %s", r.status, r.body)
	}
	anon := newBrowser("192.0.2.52")
	if r := f.s.do(anon, "GET", orgPath+"/members", nil, bearerOf(mine)...); r.status != 200 {
		t.Fatalf("my token: %d %s", r.status, r.body)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/tokens/"+mineID.String()+"/revoke", map[string]any{}); r.status != 204 {
		t.Fatalf("revoking my token: %d %s", r.status, r.body)
	}
	f.w.tick(f.s, f.o)
	f.w.tick(f.s, f.o)
	for _, srv := range []*server{f.s, f.o} {
		if r := srv.do(anon, "GET", orgPath+"/members", nil, bearerOf(mine)...); r.status != 401 {
			t.Errorf("a revoked token: %d", r.status)
		}
	}
	f.repeatedRevoke(t, mineID)
	if n := f.w.ledgerKinds(f.scope)[access.KindTokenRevoked]; n != 1 {
		t.Errorf("%d revocations recorded", n)
	}
	if err := json.Unmarshal(f.s.do(f.owner, "GET", orgPath+"/tokens", nil).body, &page); err != nil || page.Items[0]["state"] != "revoked" || page.Items[0]["revoke_reason"] != "revoked" {
		t.Errorf("the revoked token in the list: %+v", page.Items)
	}
}

// repeatedRevoke wants a second revoke of a token to answer as the first did.
func (f *tokenAPI) repeatedRevoke(t *testing.T, id uuid.UUID) {
	t.Helper()
	if r := f.s.do(f.owner, "POST", orgPath+"/tokens/"+id.String()+"/revoke", map[string]any{}); r.status != 204 {
		t.Errorf("a repeated revoke: %d %s", r.status, r.body)
	}
}

// Disabling a service account ends every token it holds, on every server, in the step that disables it; it is recorded once, and a
// token cannot be made for it afterwards.
func TestDisablingAServiceAccountEndsItsTokens(t *testing.T) {
	f := newTokenAPI(t)
	acc := f.account(t, "deployer", "service", "viewer")
	var texts []string
	for range 3 {
		texts = append(texts, field(t, made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "ci"}), 201), "token"))
	}
	anon := newBrowser("192.0.2.53")
	if r := f.o.do(anon, "GET", orgPath+"/members", nil, bearerOf(texts[0])...); r.status != 200 {
		t.Fatalf("an account's token: %d %s", r.status, r.body)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/disable", map[string]any{}); r.status != 204 {
		t.Fatalf("disable: %d %s", r.status, r.body)
	}
	f.w.tick(f.s, f.o)
	f.w.tick(f.s, f.o)
	for _, text := range texts {
		for _, srv := range []*server{f.s, f.o} {
			if r := srv.do(anon, "GET", orgPath+"/members", nil, bearerOf(text)...); r.status != 401 {
				t.Errorf("a token of a disabled account: %d", r.status)
			}
		}
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/disable", map[string]any{}); r.status != 204 {
		t.Errorf("a second disable: %d %s", r.status, r.body)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "late"}); r.status != 404 {
		t.Errorf("a token for a disabled account: %d %s", r.status, r.body)
	}
	kinds := f.w.ledgerKinds(f.scope)
	if kinds[access.KindServiceAccountDisabled] != 1 || kinds[access.KindTokenRevoked] != 3 {
		t.Errorf("the ledger: %v", kinds)
	}
	var list struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(f.s.do(f.owner, "GET", orgPath+"/service-accounts", nil).body, &list); err != nil || len(list.Items) != 1 || list.Items[0]["state"] != "disabled" {
		t.Errorf("the accounts: %v %+v", err, list)
	}
	if r := f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+uuid.NewString()+"/disable", map[string]any{}); r.status != 404 {
		t.Errorf("an account that is not there: %d", r.status)
	}
}

// A retried making of a token, under the same Idempotency-Key, makes no second token and never shows the token again.
func TestARetriedMintNeverReturnsTheTokenAgain(t *testing.T) {
	f := newTokenAPI(t)
	acc := f.account(t, "deployer", "service", "viewer")
	for _, path := range []string{orgPath + "/tokens", orgPath + "/service-accounts/" + acc.String() + "/tokens"} {
		before := f.issued()
		key := []string{"Idempotency-Key", uuid.NewString()}
		first := made(t, f.s.do(f.owner, "POST", path, map[string]any{"name": "ci", "role": "viewer"}, key...), 201)
		again := f.o.do(f.owner, "POST", path, map[string]any{"name": "ci", "role": "viewer"}, key...)
		retried := made(t, again, 201)
		if first["token"] == nil || retried["token"] != nil || retried["note"] == nil || retried["id"] != first["id"] {
			t.Errorf("%s: first %v, retry %v", path, first, retried)
		}
		if strings.Contains(string(again.body), field(t, first, "token")) {
			t.Errorf("%s: the retry holds the token", path)
		}
		if f.issued() != before+1 {
			t.Errorf("%s: %d tokens made", path, f.issued()-before)
		}
	}
}

// A suspended Organization is read and nothing is made or ended in it.
func TestASuspendedOrganizationMintsNothing(t *testing.T) {
	f := newTokenAPI(t)
	acc := f.account(t, "deployer", "service", "viewer")
	text, tokenID := f.token(t, f.owner, "viewer")
	if _, err := f.w.cell.Suspend(t.Context(), f.scope.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", orgPath + "/tokens", map[string]any{"name": "x", "role": "viewer"}},
		{"POST", orgPath + "/tokens/" + tokenID.String() + "/revoke", map[string]any{}},
		{"POST", orgPath + "/service-accounts", map[string]any{"name": "other", "kind": "service", "role": "viewer"}},
		{"POST", orgPath + "/service-accounts/" + acc.String() + "/disable", map[string]any{}},
		{"POST", orgPath + "/service-accounts/" + acc.String() + "/tokens", map[string]any{"name": "x"}},
	} {
		if r := f.s.do(f.owner, c.method, c.path, c.body); r.code(t) != "organization_suspended" {
			t.Errorf("%s %s: %d %s", c.method, c.path, r.status, r.body)
		}
	}
	for _, path := range []string{orgPath + "/tokens", orgPath + "/service-accounts", orgPath + "/service-accounts/" + acc.String() + "/tokens"} {
		if r := f.s.do(f.owner, "GET", path, nil); r.status != 200 {
			t.Errorf("GET %s: %d %s", path, r.status, r.body)
		}
	}
	if r := f.s.do(newBrowser("192.0.2.54"), "GET", orgPath+"/members", nil, bearerOf(text)...); r.status != 200 {
		t.Errorf("the token of a suspended Organization: %d", r.status)
	}
}

// Every write of the token routes is recorded: the ledger holds an entry for each, and a server whose ledger records nothing commits
// none of them.
func TestEveryTokenWriteIsRecorded(t *testing.T) {
	f := newTokenAPI(t)
	acc := f.account(t, "deployer", "service", "viewer")
	_, tokenID := f.token(t, f.owner, "viewer")
	made(t, f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/tokens", map[string]any{"name": "ci"}), 201)
	f.s.do(f.owner, "POST", orgPath+"/tokens/"+tokenID.String()+"/revoke", map[string]any{})
	f.s.do(f.owner, "POST", orgPath+"/service-accounts/"+acc.String()+"/disable", map[string]any{})
	kinds := f.w.ledgerKinds(f.scope)
	want := map[entry.Kind]int{access.KindServiceAccountCreated: 1, access.KindTokenIssued: 2, access.KindTokenRevoked: 2, access.KindServiceAccountDisabled: 1}
	for k, n := range want {
		if kinds[k] != n {
			t.Errorf("%s: %d entries, want %d", k, kinds[k], n)
		}
	}
	silent := f.w.serverRecording(recordsNothing{})
	silent.run()
	f.w.tick(f.s, f.o, silent)
	for _, c := range []struct {
		path string
		body any
	}{
		{orgPath + "/service-accounts", map[string]any{"name": "ghost", "kind": "service", "role": "viewer"}},
		{orgPath + "/tokens", map[string]any{"name": "ghost", "role": "viewer"}},
	} {
		if r := silent.do(f.owner, "POST", c.path, c.body); r.status != 500 {
			t.Errorf("%s with a ledger that records nothing: %d %s", c.path, r.status, r.body)
		}
	}
	if err := wall.InOrg(t.Context(), f.scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		accounts, err := access.ListServiceAccounts(ctx, tx, f.scope, uuid.Nil, 50)
		if err == nil && len(accounts) != 1 {
			t.Errorf("%d service accounts after a write that recorded nothing", len(accounts))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A list of tokens or accounts is a page of at most the limit, with a cursor, and a page is read by an index: every token of a
// holder comes once, in order.
func TestTheListsOfTokensAndAccountsArePaged(t *testing.T) {
	f := newTokenAPI(t)
	for range 5 {
		f.token(t, f.owner, "viewer")
		f.account(t, "a"+strings.ReplaceAll(uuid.NewString()[:8], "-", ""), "service", "viewer")
	}
	for _, path := range []string{orgPath + "/tokens", orgPath + "/service-accounts"} {
		var seen []string
		cursor := ""
		for pages := 0; pages < 10; pages++ {
			q := "?limit=2"
			if cursor != "" {
				q += "&cursor=" + cursor
			}
			var page struct {
				Items []map[string]any `json:"items"`
				Next  string           `json:"next_cursor"`
			}
			r := f.s.do(f.owner, "GET", path+q, nil)
			if err := json.Unmarshal(r.body, &page); err != nil || r.status != 200 || len(page.Items) > 2 {
				t.Fatalf("%s: %d %s", path, r.status, r.body)
			}
			for _, it := range page.Items {
				seen = append(seen, field(t, it, "id"))
			}
			if cursor = page.Next; cursor == "" {
				break
			}
		}
		if len(seen) != 5 {
			t.Errorf("%s: %d items over the pages", path, len(seen))
		}
		for i := 1; i < len(seen); i++ {
			if seen[i-1] >= seen[i] {
				t.Errorf("%s: not in order: %v", path, seen)
			}
		}
	}
	if r := f.s.do(f.owner, "GET", orgPath+"/tokens?limit=201", nil); r.status != 400 {
		t.Errorf("a page over the maximum: %d", r.status)
	}
}

// Every route that takes an id of an account or a token answers an id of another Organization exactly as it answers an id nobody has:
// the same status and the same problem, but for the request's id.
func TestTokenRoutesOfAnotherOrganizationAnswerNotFound(t *testing.T) {
	f := newTokenAPI(t)
	other := f.s.org("globex")
	member, err := f.s.svc.AddBareMemberForTest(asOperator(t), other.Organization().ID(), access.RoleOwner)
	if err != nil {
		t.Fatal(err)
	}
	var account uuid.UUID
	var token access.Minted
	err = wall.InOrg(asMemberOf(t), other, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		a, err2 := f.s.svc.CreateServiceAccount(ctx, tx, other, access.AccountService, "theirs", "viewer")
		if err2 != nil {
			return err2
		}
		account = a.ID
		token, err = f.s.svc.MintToken(ctx, tx, other, access.NewToken{Holder: access.TokenHolder{Kind: access.HolderMember, ID: member}, Name: "theirs", Role: "viewer", Life: access.PersonalLife, CreatedByKind: access.MadeByMember, CreatedBy: member})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	own := f.account(t, "mine", "service", "viewer")
	for _, c := range []struct {
		name, method, path string
		body               any
	}{
		{"revoke a token", "POST", orgPath + "/tokens/%s/revoke", map[string]any{}},
		{"disable an account", "POST", orgPath + "/service-accounts/%s/disable", map[string]any{}},
		{"make a token for an account", "POST", orgPath + "/service-accounts/%s/tokens", map[string]any{"name": "x"}},
		{"list the tokens of an account", "GET", orgPath + "/service-accounts/%s/tokens", nil},
		{"revoke a token of an account", "POST", orgPath + "/service-accounts/" + own.String() + "/tokens/%s/revoke", map[string]any{}},
		{"revoke a token of another's account", "POST", orgPath + "/service-accounts/" + account.String() + "/tokens/%s/revoke", map[string]any{}},
	} {
		id := token.ID
		if strings.Contains(c.path, "service-accounts/%s") {
			id = account
		}
		foreign := f.s.do(f.owner, c.method, strings.Replace(c.path, "%s", id.String(), 1), c.body)
		absent := f.s.do(f.owner, c.method, strings.Replace(c.path, "%s", uuid.NewString(), 1), c.body)
		if foreign.status != 404 || !equal(problemOf(t, foreign), problemOf(t, absent)) || foreign.status != absent.status {
			t.Errorf("%s: another Organization's id: %d %s; a random id: %d %s", c.name, foreign.status, foreign.body, absent.status, absent.body)
		}
	}
	// What the other Organization has is untouched.
	if tokens := f.w.ledgerKinds(other)[access.KindTokenRevoked] + f.w.ledgerKinds(other)[access.KindServiceAccountDisabled]; tokens != 0 {
		t.Errorf("%d changes made in the other Organization", tokens)
	}
}
