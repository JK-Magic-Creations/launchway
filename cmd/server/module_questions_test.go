package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// asker is a caller of the questions test: how they sign a request, and the role they hold.
type asker struct {
	name, role string
	as         func(req *http.Request)
}

// sendAs sends a request to the API as the caller and answers the status, the body and the ETag.
func (w *gitTokenWorld) sendAs(t *testing.T, as func(req *http.Request), method, path, body, etag string) (int, map[string]any, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, w.base+"/v1/organizations/acme"+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	as(req)
	req.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	if etag != "" {
		req.Header.Set("If-Match", etag)
	}
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	derr := json.NewDecoder(res.Body).Decode(&out)
	if cerr := res.Body.Close(); derr != nil || cerr != nil {
		t.Fatalf("%s %s: %d %v %v", method, path, res.StatusCode, derr, cerr)
	}
	return res.StatusCode, out, res.Header.Get("ETag")
}

// serviceToken makes a service account of the role and a token for it.
func (w *gitTokenWorld) serviceToken(t *testing.T, role string) access.Minted {
	t.Helper()
	var m access.Minted
	if err := wall.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), w.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		account, err := w.svc.CreateServiceAccount(ctx, tx, w.acme, access.AccountService, "tool-"+role, role)
		if err != nil {
			return err
		}
		m, err = w.svc.MintToken(ctx, tx, w.acme, access.NewToken{Holder: access.TokenHolder{Kind: access.HolderService, ID: account.ID}, Name: "ci",
			Role: role, Life: access.ServiceLife, CreatedByKind: access.MadeByMember, CreatedBy: uuid.New()})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return m
}

// tokenOf makes a token of the role with the colleague's session.
func (w *gitTokenWorld) tokenOf(t *testing.T, c colleague, role string) access.CreatedToken {
	t.Helper()
	status, body := w.r.browse(c.o.cookies, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "tool-" + role, "role": role})
	var made access.CreatedToken
	if err := json.Unmarshal(body, &made); status != http.StatusCreated || err != nil {
		t.Fatalf("a token of the role %s: %d %s", role, status, body)
	}
	return made
}

// askers are the session of an Owner, their tokens of three roles, and the tokens of service accounts of two.
func (w *gitTokenWorld) askers(t *testing.T) []asker {
	t.Helper()
	c := w.colleague(t, "Sam Example")
	out := []asker{{"an Owner's session", access.RoleOwner, c.o.signs}, {"an Owner's token", access.RoleOwner, withToken(c.token)}}
	for _, role := range []string{"maintainer", "developer"} {
		out = append(out, asker{"an Owner's token made as a " + role, role, withToken(w.tokenOf(t, c, role).Token)},
			asker{"the service account of a " + role, role, withToken(w.serviceToken(t, role).Text)})
	}
	return out
}

// Every question a module asks inside its unit of work is answered while the server's memory of rights is not trusted, as it is not just after
// a start and while its feed is late: yes to who holds the permission and no, never a failure, to who does not. A new caller of the kit's
// question belongs in the list of asks.
func TestTheQuestionsOfModulesInsideAUnitAreAnsweredWithNoMemory(t *testing.T) {
	w := gitTokenWorldWired(t, publicGitURL, wiring{memoryOff: true})
	w.repository(t, "payments", gitmodule.Private)
	dir, first := w.local(t)
	w.must(t, dir, w.owner.Text, "push", "-q", w.url("acme", "payments"), "main")
	if status, made := w.api(t, http.MethodPut, commitsOf, fmt.Sprintf(`{"branch":"main","new_branch":"topic","base":%q,"title":"Add n","changes":[{"action":"add","path":"n.txt","text":"n\n"}],"pull_request":{"target_branch":"main"}}`, first)); status != http.StatusCreated {
		t.Fatalf("the pull request: %d %v", status, made)
	}
	_, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/payments", "", "")
	status, pool := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"linux"}`, "pool-linux")
	if status != http.StatusCreated {
		t.Fatalf("the pool: %d %v", status, pool)
	}
	pull := "/git/repositories/payments/pulls/1"
	asks := []struct {
		name  string
		holds string // the roles that hold the permission asked for inside the unit
		send  func(as func(*http.Request), n int) (int, map[string]any)
		done  int
	}{
		{"git.read, to link a pipeline to a repository", "owner maintainer developer", func(as func(*http.Request), n int) (int, map[string]any) {
			status, body, _ := w.sendAs(t, as, "POST", "/pipelines", fmt.Sprintf(`{"name":"linked-%d","repository_url":%q,"repository_id":%q,"pool_id":%q}`, n, publicGitURL+"/acme/payments.git", repo["id"], pool["id"]), "")
			return status, body
		}, http.StatusCreated},
		{"pipelines.credentials, to name a credential", "owner maintainer", func(as func(*http.Request), n int) (int, map[string]any) {
			status, body, _ := w.sendAs(t, as, "POST", "/pipelines", fmt.Sprintf(`{"name":"outside-%d","repository_url":"https://git.example.com/acme/shop.git","credential":{"store":"vault","key":"apps/git/robot","field":"token"},"pool_id":%q}`, n, pool["id"]), "")
			if status == http.StatusUnauthorized && fmt.Sprint(body["code"]) == "step_up_required" {
				return http.StatusCreated, body // the right is held, and the passkey is asked for after it, which a token has none of
			}
			return status, body
		}, http.StatusCreated},
		{"delivery.protect, to open an environment", "owner", func(as func(*http.Request), n int) (int, map[string]any) {
			status, body, _ := w.sendAs(t, as, "POST", "/delivery/environments", fmt.Sprintf(`{"name":"live-%d","tier":"production","protection":"open"}`, n), "")
			return status, body
		}, http.StatusCreated},
		{"git.pull_admin, to change another's pull request", "owner maintainer", func(as func(*http.Request), n int) (int, map[string]any) {
			_, _, etag := w.sendAs(t, as, "GET", pull, "", "")
			status, body, _ := w.sendAs(t, as, "PATCH", pull, fmt.Sprintf(`{"title":"Change %d"}`, n), etag)
			return status, body
		}, http.StatusOK},
	}
	for n, who := range w.askers(t) {
		for _, a := range asks {
			status, body := a.send(who.as, n)
			switch held := strings.Contains(" "+a.holds+" ", " "+who.role+" "); {
			case held && status != a.done:
				t.Errorf("%s, %s: %d %v, want %d", a.name, who.name, status, body, a.done)
			case !held && status != http.StatusForbidden && status != http.StatusNotFound:
				t.Errorf("%s, %s, who does not hold it: %d %v", a.name, who.name, status, body)
			}
		}
	}
	w.endedAskersAreRefused(t, func(as func(*http.Request), n int) []int {
		var out []int
		for _, a := range asks {
			status, _ := a.send(as, n)
			out = append(out, status)
		}
		return out
	})
}

// endedAskersAreRefused wants everything refused, and nothing to fail, for a token that was revoked and for a member whose role was lowered to
// one that holds none of the permissions.
func (w *gitTokenWorld) endedAskersAreRefused(t *testing.T, all func(as func(*http.Request), n int) []int) {
	t.Helper()
	c := w.colleague(t, "Kim Example")
	revoked := w.tokenOf(t, c, access.RoleOwner)
	w.revoke(t, revoked.ID)
	if status, body := w.r.browse(w.session.cookies, "PUT", c.address+"/role", map[string]string{"role": "viewer"}); status != http.StatusNoContent {
		t.Fatalf("lower the role: %d %s", status, body)
	}
	for name, as := range map[string]func(*http.Request){"a revoked token": withToken(revoked.Token), "the session of a lowered role": c.o.signs, "the token of a lowered role": withToken(c.token)} {
		for i, status := range all(as, 100) {
			if status != http.StatusUnauthorized && status != http.StatusForbidden && status != http.StatusNotFound {
				t.Errorf("%s, question %d: %d, want a refusal", name, i, status)
			}
		}
	}
}

// The identity part gives its roles the permissions of the contract that is served, none left out: a part of the contract it is not told of is
// one no role holds the permissions of, and refuses everyone.
func TestTheRolesHoldThePermissionsOfTheWholeServedContract(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	status, text, _ := r.call("GET", "/v1/openapi.json", alice, "")
	served, err := contract.Parse([]byte(text))
	if status != http.StatusOK || err != nil {
		t.Fatalf("the served contract: %d %v", status, err)
	}
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		t.Fatal(err)
	}
	held, err := permissionsServed(set)
	if err != nil {
		t.Fatal(err)
	}
	if want := served.Permissions(); len(want) == 0 || !reflect.DeepEqual(held, want) {
		t.Errorf("the identity part is given %d permissions and the served contract declares %d", len(held), len(want))
	}
}

// The same questions are answered for a caller of the tools endpoint, inside a unit and after one: as for the token the endpoint is called with.
// A decision is no tool, whoever asks.
func TestTheQuestionsOfModulesAreAnsweredThroughTheToolsEndpoint(t *testing.T) {
	for name, off := range map[string]bool{"with a memory of rights": false, "with none": true} {
		t.Run(name, func(t *testing.T) { questionsThroughTheTools(t, off) })
	}
}

func questionsThroughTheTools(t *testing.T, memoryOff bool) {
	t.Helper()
	w := gitTokenWorldWired(t, publicGitURL, wiring{memoryOff: memoryOff})
	w.repository(t, "payments", gitmodule.Private)
	dir, first := w.local(t)
	w.must(t, dir, w.owner.Text, "push", "-q", w.url("acme", "payments"), "main")
	_, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/payments", "", "")
	status, pool := w.callAs(t, w.owner.Text, "POST", "/v1/organizations/acme/station-pools", `{"name":"linux"}`, "pool-linux")
	if status != http.StatusCreated {
		t.Fatalf("the pool: %d %v", status, pool)
	}
	c := w.colleague(t, "Sam Example")
	tool := func(token, name, args string) (bool, string) {
		t.Helper()
		_, body, _ := w.sendAs(t, withToken(token), "POST", "/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args), "")
		result := obj(body["result"])
		return result != nil && !is(result["isError"], true), fmt.Sprint(body)
	}
	for role, token := range map[string]string{access.RoleOwner: c.token, "developer": w.tokenOf(t, c, "developer").Token} {
		owner := role == access.RoleOwner
		for name, ask := range map[string]struct {
			tool, args string
			done       bool
		}{
			"git.read, to link a pipeline":                                                {"pipelines_create_pipeline", fmt.Sprintf(`{"idempotency_key":"link-%[1]s-0001","body":{"name":"linked-%[1]s","repository_url":%[2]q,"repository_id":%[3]q,"pool_id":%[4]q}}`, role, publicGitURL+"/acme/payments.git", repo["id"], pool["id"]), true},
			"pipelines.credentials, to name a credential, which is a decision":            {"pipelines_create_pipeline", fmt.Sprintf(`{"idempotency_key":"outside-%[1]s-0001","body":{"name":"outside-%[1]s","repository_url":"https://git.example.com/acme/shop.git","credential":{"store":"vault","key":"apps/git/robot","field":"token"},"pool_id":%[2]q}}`, role, pool["id"]), false},
			"git.push after the unit, to commit files":                                    {"git_commit_files", fmt.Sprintf(`{"repository":"payments","body":{"branch":"main","new_branch":"topic-%[1]s","base":%[2]q,"title":"Add n","changes":[{"action":"add","path":"n.txt","text":"n\n"}]}}`, role, first), true},
			"git.push_default after the unit, to commit on the default branch":            {"git_commit_files", fmt.Sprintf(`{"repository":"payments","body":{"branch":"main","base":%q,"title":"Add m","changes":[{"action":"add","path":"m-%s.txt","text":"m\n"}]}}`, first, role), owner},
			"no question: a tier less strict than the name, which is noted and not given": {"delivery_ensure_environment", fmt.Sprintf(`{"idempotency_key":"loosen-%[1]s-0001","body":{"name":"production-%[1]s","tier":"dev"}}`, role), owner},
			"no question: a decision, which is no tool":                                   {"delivery_create_environment", fmt.Sprintf(`{"idempotency_key":"decide-%[1]s-0001","body":{"name":"live-%[1]s","tier":"production","protection":"open"}}`, role), false},
		} {
			if done, said := tool(token, ask.tool, ask.args); done != ask.done {
				t.Errorf("%s, %s: done %v, want %v: %s", name, role, done, ask.done, said)
			}
		}
	}
	// What the tool did is read back, not taken from its status: the environment is as strict as its name reads. That the reading would
	// tell a loosened one is shown by one that is: made by a person with the Owner's token, over the plain API.
	if why := w.loosened(t, "production-"+access.RoleOwner); why != "" {
		t.Errorf("the protection was loosened through a tool: %s", why)
	}
	if status, _, _ := w.sendAs(t, withToken(c.token), "POST", "/delivery/environments", `{"name":"production-direct","tier":"dev"}`, ""); status != http.StatusCreated {
		t.Fatalf("an Owner makes a looser environment: %d", status)
	}
	if w.loosened(t, "production-direct") == "" {
		t.Error("an environment that is looser than its name is not told from one that is not")
	}
	w.bypassIsNotTheTools(t, tool, c, first)
}

// loosened reads an environment and says in what it is less strict than one of production, or nothing when it is not.
func (w *gitTokenWorld) loosened(t *testing.T, name string) string {
	t.Helper()
	status, e, _ := w.sendAs(t, withToken(w.owner.Text), "GET", "/delivery/environments/"+name, "", "")
	if status != http.StatusOK {
		t.Fatalf("read the environment %s: %d %v", name, status, e)
	}
	like := obj(e["effective"])["production_like"]
	if e["tier"] != "production" || !is(like, true) || e["protection"] == "open" {
		return fmt.Sprintf("tier %v, production-like %v, protection %v", e["tier"], like, e["protection"])
	}
	return ""
}

// bypassIsNotTheTools names a person in a rule as one who may bypass it: they push to its branch with their token, and a tool called with
// the same token does not.
func (w *gitTokenWorld) bypassIsNotTheTools(t *testing.T, tool func(token, name, args string) (bool, string), c colleague, base string) {
	t.Helper()
	w.makeRule(t, "payments", fmt.Sprintf(`{"pattern":"refs/heads/frozen-*","allow_direct":false,"bypass":[%q],"bypass_reason":"the release manager"}`, c.member.String()))
	commit := func(branch string) string {
		return fmt.Sprintf(`{"branch":"main","new_branch":%q,"base":%q,"title":"Add f","changes":[{"action":"add","path":"f.txt","text":"f\n"}]}`, branch, base)
	}
	if done, said := tool(c.token, "git_commit_files", fmt.Sprintf(`{"repository":"payments","body":%s}`, commit("frozen-tool"))); done || !strings.Contains(said, "frozen-tool") {
		t.Errorf("a tool bypassed a rule in the name of the person: %v %s", done, said)
	}
	if status, said := w.callAs(t, c.token, "PUT", "/v1/organizations/acme/git/repositories/payments/commits", commit("frozen-direct"), ""); status != http.StatusCreated {
		t.Errorf("the person the rule names, with the same token: %d %v", status, said)
	}
}
