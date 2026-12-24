package projects_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The nearest value wins, an environment's own before the one for every environment, and a lock of the Organization over all.
func TestResolveTakesTheNearestValueUnlessTheOrganizationLockedOne(t *testing.T) {
	p := uuid.MustParse("0192a3b4-2222-7000-8000-000000000001")
	row := func(project uuid.UUID, env, value string) projects.Variable {
		return projects.Variable{Project: project, Name: "region", Environment: env, Value: value}
	}
	all := []projects.Variable{row(uuid.Nil, "", "org"), row(uuid.Nil, "prod", "org-prod"), row(p, "", "project"), row(p, "prod", "project-prod")}
	locked := func(i int) []projects.Variable {
		out := append([]projects.Variable(nil), all...)
		out[i].Locked = true
		return out
	}
	for _, c := range []struct {
		name  string
		rows  []projects.Variable
		env   string
		want  string
		chain int
	}{
		{"the Project over the Organization", all, "", "project", 2},
		{"the Project's own of the environment", all, "prod", "project-prod", 4},
		{"another environment has no value of its own", all, "staging", "project", 2},
		{"the Project's for all over the Organization's of the environment", all[:3], "prod", "project", 3},
		{"the Organization's of the environment", all[:2], "prod", "org-prod", 2},
		{"a lock for all binds every environment", locked(0), "prod", "org", 4},
		{"a lock of an environment binds it", locked(1), "prod", "org-prod", 4},
		{"a lock of an environment binds no other", locked(1), "", "project", 2},
	} {
		got := projects.Resolve(c.rows, c.env)
		if len(got) != 1 || got[0].Value != c.want || len(got[0].Chain) != c.chain {
			t.Errorf("%s: %+v, want %s from %d values", c.name, got, c.want, c.chain)
		}
	}
}

func TestVariablesOverHTTP(t *testing.T) {
	w := newAPIWorld(t)
	org := base
	var project projects.ProjectJSON
	w.do(http.MethodPost, base+"/projects", map[string]any{"name": "pay"}).into(t, &project)
	mine := org + "/projects/" + project.ID.String() + "/variables"
	ask := func(method, path, body string, status int) string {
		t.Helper()
		var in any
		if body != "" {
			in = json.RawMessage(body)
		}
		r := w.do(method, path, in)
		if r.status != status {
			t.Fatalf("%s %s %s: %d %s, want %d", method, path, body, r.status, r.body, status)
		}
		return string(r.body)
	}
	ask(http.MethodPut, org+"/variables/region", `{"type":"string","value":"eu"}`, 200)
	ask(http.MethodPut, mine+"/region", `{"type":"string","value":"us"}`, 200)
	if got := ask(http.MethodGet, mine, "", 200); !strings.Contains(got, `"value":"us"`) || !strings.Contains(got, `"level":"organization"`) {
		t.Fatal(got)
	}
	// A name keeps the Organization's type, a number is one, and nothing that looks like a credential is kept.
	ask(http.MethodPut, mine+"/region", `{"type":"number","value":"1"}`, 422)
	ask(http.MethodPut, mine+"/count", `{"type":"number","value":"many"}`, 422)
	ask(http.MethodPut, mine+"/LaunchWay_commit", `{"type":"string","value":"x"}`, 422)
	for _, secret := range []string{"AKIA" + "ABCDEFGHIJKLMNOP", "-----BEGIN RSA PRIVATE KEY-----", "postgres://app:hunter2@db/x"} {
		if got := ask(http.MethodPut, mine+"/token", `{"type":"string","value":"`+secret+`"}`, 422); strings.Contains(got, secret) {
			t.Fatalf("the refusal repeats the value: %s", got)
		}
	}
	ask(http.MethodPut, org+"/variables/region/lock", `{"locked":true}`, 200)
	ask(http.MethodPut, mine+"/region", `{"type":"string","value":"ap"}`, 409)
	ask(http.MethodDelete, org+"/variables/region", "", 409)
	if got := ask(http.MethodGet, mine, "", 200); !strings.Contains(got, `"value":"eu","description":"","trusted_only":false,"locked":true`) {
		t.Fatal(got)
	}
	ask(http.MethodPut, org+"/variables/region/lock", `{"locked":false}`, 200)
	ask(http.MethodDelete, mine+"/region", "", 204)
	ask(http.MethodDelete, mine+"/region", "", 404)
	ask(http.MethodDelete, org+"/variables/region", "", 204)
	history := ask(http.MethodGet, org+"/variables/region/history", "", 200)
	if strings.Count(history, `"action"`) != 4 || !strings.HasPrefix(history, `{"items":[{"environment":"","action":"deleted"`) {
		t.Fatal(history)
	}
	// The other Organization sees nothing of it.
	if got := w.do(http.MethodGet, "/v1/organizations/other/variables/region/history", nil); got.status != 200 || strings.Contains(string(got.body), "eu") {
		t.Fatalf("%d %s", got.status, got.body)
	}
	if got := w.do(http.MethodGet, "/v1/organizations/other/projects/"+project.ID.String()+"/variables", nil); got.status != 404 {
		t.Fatalf("%d %s", got.status, got.body)
	}
}

// A set that leaves the value as it was adds nothing to the history, the history keeps the newest hundred, and a description is
// held to what a value is held to.
func TestTheHistoryOfAVariableIsOfItsValuesAndBounded(t *testing.T) {
	w := newAPIWorld(t)
	path := base + "/variables/region"
	set := func(value, description string, status int) {
		t.Helper()
		if r := w.do(http.MethodPut, path, map[string]any{"type": "string", "value": value, "description": description}); r.status != status {
			t.Fatalf("set %q %q: %d %s, want %d", value, description, r.status, r.body, status)
		}
	}
	changes := func() int {
		t.Helper()
		var out projects.VariableHistory
		w.do(http.MethodGet, path+"/history", nil).into(t, &out)
		return len(out.Items)
	}
	set("eu", "", 200)
	set("eu", "", 200)
	set("eu", "where it runs", 200)
	if got := changes(); got != 1 {
		t.Errorf("after one value and two sets that left it: %d changes", got)
	}
	// Past the limit of requests a client may make, so these go to the part itself.
	if err := w.mem.InOrg(actortest.User(t.Context(), person, uuid.New()), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for n := range 105 {
			if _, err := w.svc.SetVariable(ctx, tx, w.scope, projects.Variable{Name: "region", Type: "string", Value: "eu-" + strconv.Itoa(n)}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got := changes(); got != 100 {
		t.Errorf("after 106 values: %d changes, want 100", got)
	}
	set("us", "a\x00b", 422)
	set("us", "AKIA" + "ABCDEFGHIJKLMNOP", 422)
}
