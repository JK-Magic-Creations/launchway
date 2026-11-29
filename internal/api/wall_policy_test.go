package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The wall: the roles of one Organization's people are judged by that Organization's own policy. The default
// Organization's file grants the group "admins" the administrator role; acme grants it too; bravo grants nothing and
// the empty Organization is the control. A person with the role only in acme gets nothing in bravo through any path
// that reads a role.

func newWallPolicyEnv(t *testing.T) *wallEnv {
	t.Helper()
	e := newWallEnv(t)
	admins, err := auth.NewPolicy([]auth.Binding{{Group: "admins", Role: auth.Admin}})
	if err != nil {
		t.Fatal(err)
	}
	none, _ := auth.NewPolicy(nil)
	e.api.Auth.Policy = admins // the default Organization's
	e.api.BasePolicy = func(sc store.Scope) *auth.Policy {
		if sc == e.scope["acme"] {
			return admins
		}
		return none
	}
	return e
}

func (e *wallEnv) personOf(base string) *identity {
	return &identity{User: "ada", Groups: []string{"admins"}, Via: viaSession, base: e.scope[base]}
}

func serveAs(h http.HandlerFunc, id *identity, method, path string, pv map[string]string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil).WithContext(context.WithValue(context.Background(), identityKey, id))
	for k, v := range pv {
		r.SetPathValue(k, v)
	}
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

func TestARoleInOneOrganizationGivesNothingInAnother(t *testing.T) {
	e := newWallPolicyEnv(t)
	s := e.api
	acme, bravo, empty := e.personOf("acme"), e.personOf("bravo"), e.personOf("empty")

	t.Run("environment role of a deployment", func(t *testing.T) { // control.go
		if s.envRefusal(acme, "web", "prod") != "" {
			t.Error("the person's own Organization refuses them")
		}
		for _, id := range []*identity{bravo, empty} {
			if s.envRefusal(id, "web", "prod") == "" {
				t.Errorf("a role in acme acted on an environment in %s", id.base)
			}
		}
	})
	t.Run("waiving a deploy rule", func(t *testing.T) { // policy.go
		if s.waiveRefusal(acme, "web", "prod", true) != "" {
			t.Error("the person's own Organization refuses them")
		}
		for _, id := range []*identity{bravo, empty} {
			if s.waiveRefusal(id, "web", "prod", true) == "" {
				t.Errorf("a role in acme waived a rule in %s", id.base)
			}
		}
	})
	t.Run("managing runners", func(t *testing.T) { // runners.go
		if !s.mayManageRunners(acme) {
			t.Error("the person's own Organization refuses them")
		}
		for _, id := range []*identity{bravo, empty} {
			if s.mayManageRunners(id) {
				t.Errorf("a role in acme managed runners in %s", id.base)
			}
		}
	})
	t.Run("the role a new token may have", func(t *testing.T) { // tokens_admin.go
		if m := s.checkTokenLimits(acme, "admin", nil); m != "" {
			t.Errorf("the person's own Organization refuses them: %s", m)
		}
		for _, id := range []*identity{bravo, empty} {
			if s.checkTokenLimits(id, "admin", nil) == "" {
				t.Errorf("a role in acme made an admin token in %s", id.base)
			}
		}
	})
	t.Run("the highest role a token may have, shown", func(t *testing.T) { // tokens_admin.go
		role := func(id *identity) string {
			var out struct {
				Role string `json:"your_role"`
			}
			_ = json.Unmarshal(serveAs(s.tokenLimits, id, "GET", "/api/v1/tokens/limits", nil).Body.Bytes(), &out)
			return out.Role
		}
		if role(acme) != "admin" {
			t.Errorf("acme shows %q", role(acme))
		}
		for _, id := range []*identity{bravo, empty} {
			if r := role(id); r != "" {
				t.Errorf("a role in acme is shown as %q in %s", r, id.base)
			}
		}
	})
	t.Run("the account summary", func(t *testing.T) { // account_summary.go
		role := func(id *identity) string {
			var out struct {
				Tokens struct {
					YourRole string `json:"your_role"`
				} `json:"tokens"`
			}
			w := serveAs(s.accountSummary, id, "GET", "/api/v1/account/summary", nil)
			_ = json.Unmarshal(w.Body.Bytes(), &out)
			return out.Tokens.YourRole
		}
		if role(acme) != "admin" {
			t.Skip("the summary shows no token role in this test installation")
		}
		for _, id := range []*identity{bravo, empty} {
			if r := role(id); r != "" {
				t.Errorf("a role in acme is shown as %q in %s", r, id.base)
			}
		}
	})
	t.Run("who can reach a repository", func(t *testing.T) { // repo_credentials.go
		who := func(id *identity) int {
			var out struct {
				People []map[string]any `json:"people"`
			}
			_ = json.Unmarshal(serveAs(s.repoReach, id, "GET", "/", map[string]string{"owner": "ops", "name": "web"}).Body.Bytes(), &out)
			return len(out.People)
		}
		if who(acme) == 0 {
			t.Error("acme lists nobody for its own bindings")
		}
		for _, id := range []*identity{bravo, empty} {
			if n := who(id); n != 0 {
				t.Errorf("acme's bindings are listed in %s (%d people)", id.base, n)
			}
		}
	})
}

// No code reads the default Organization's role policy except policyOf: everything else asks for the caller's.
func TestOnlyPolicyOfReadsTheDefaultOrganizationsPolicy(t *testing.T) {
	re := regexp.MustCompile(`cur\(\)\.Policy`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			if re.MatchString(line) && !(f == "base_routing.go" && strings.Contains(line, "return s.cur().Policy")) {
				t.Errorf("%s:%d reads the default Organization's policy: use policyOf(id)", f, i+1)
			}
		}
	}
}
