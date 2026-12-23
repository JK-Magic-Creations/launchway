package main

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The callers of the Git module's tests, one for each role of the contract's table, and one who holds nothing.
const (
	viewer          = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61"
	developer       = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62"
	maintainer      = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a63"
	outsider        = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a64"
	visibilityOwner = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a65"
)

// repos is the address of the repositories of the Organization acme.
const repos = "/v1/organizations/acme/git/repositories"

// holds is an Authorizer that gives each caller the permissions listed for it, as a role would, and refuses every other. It notes
// the permission each request declared.
type holds struct {
	byCaller map[string][]string
	asked    *[]string
}

func (h holds) Authorize(_ context.Context, req api.AuthzRequest) error {
	*h.asked = append(*h.asked, req.OperationID+" "+req.Permission)
	if slices.Contains(h.byCaller[req.Principal.ID.String()], req.Permission) {
		return nil
	}
	return api.ErrDenied
}

func (h holds) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return h.Authorize(ctx, req)
}

// gitRoles is a server whose callers hold the permissions of the roles, with the repository payments made by a developer.
type gitRoles struct {
	*running
	asked *[]string
	acme  tenancy.Organization
}

func startGitRoles(t *testing.T) gitRoles {
	t.Helper()
	asked := new([]string)
	// The platform's Git server keeps its repositories on disk, so the server runs with the transport on: it refuses a repository
	// it could not keep.
	ctx, stop := context.WithCancel(t.Context())
	s := newSetup(t)
	s.args = append(s.args, "-git-listen", freeAddress(t), "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"))
	_, acme := seedOrganization(t, s, nil)
	r := launch(ctx, t, s, wiring{gitRunner: versionRunner{}, clock: gitDoorClock{}, authenticator: bearer{}, authorizer: holds{asked: asked, byCaller: map[string][]string{
		viewer:          {"git.read"},
		developer:       {"git.read", "git.create"},
		maintainer:      {"git.read", "git.create", "git.admin"},
		visibilityOwner: {"git.read", "git.create", "git.admin", "git.visibility"},
	}}}, stop)
	g := gitRoles{running: r, asked: asked, acme: acme}
	if status := g.create(developer, "payments"); status != 201 {
		t.Fatalf("a developer makes a repository: %d", status)
	}
	return g
}

func (g gitRoles) create(who, name string) int {
	g.t.Helper()
	status, _, _ := g.call("POST", repos, who, `{"name":"`+name+`"}`, "Idempotency-Key", "key-"+name+"-"+who[len(who)-2:])
	return status
}

func (g gitRoles) archive(who string) int {
	g.t.Helper()
	status, _, _ := g.call("PATCH", repos+"/payments", who, `{"archived":true}`, "If-Match", "*")
	return status
}

// A role that does not hold the permission an operation of the Git module declares is refused that operation by the real
// server's door, for a read (git.read), a creation (git.create) and a change (git.admin), and the refusal leaves nothing
// changed; the same caller is let in for the permission it holds.
func TestTheRealServerRefusesAGitOperationToARoleWithoutItsPermission(t *testing.T) {
	g := startGitRoles(t)
	// A read needs git.read.
	for who, want := range map[string]int{viewer: 200, developer: 200, outsider: 404} {
		if status, body, _ := g.call("GET", repos, who, ""); status != want {
			t.Errorf("the list of repositories for %s: %d %s, want %d", who, status, body, want)
		}
	}
	if status, _, _ := g.call("GET", repos+"/payments", outsider, ""); status != 404 {
		t.Errorf("a repository read by a caller without git.read: %d", status)
	}
	// A creation needs git.create: a viewer's and an outsider's make nothing.
	for _, who := range []string{viewer, outsider} {
		if status := g.create(who, "refused"); status != 404 {
			t.Errorf("a repository made by %s: %d", who, status)
		}
	}
	// A change needs git.admin: a developer's leaves the repository as it was.
	if status := g.archive(developer); status != 404 {
		t.Errorf("a change by a developer: %d", status)
	}
	status, body, _ := g.call("GET", repos, maintainer, "")
	if status != 200 || strings.Contains(body, "refused") || !strings.Contains(body, `"payments"`) || strings.Contains(body, `"archived":true`) {
		t.Errorf("the repositories after the refusals: %d %s", status, body)
	}
	if status := g.archive(maintainer); status != 200 {
		t.Errorf("a change by a maintainer: %d", status)
	}
	// Each operation declared the permission of its contract.
	for _, want := range []string{"gitListRepositories git.read", "gitCreateRepository git.create", "gitUpdateRepository git.admin"} {
		if !slices.Contains(*g.asked, want) {
			t.Errorf("the authorizer was never asked %q; it was asked %q", want, *g.asked)
		}
	}
	g.stop()
	<-g.done
}

// problem is the answer to a request, but for the id of the request: its status and the problem it carries.
func (g gitRoles) problem(method, path, who, body string, headers ...string) string {
	g.t.Helper()
	status, text, _ := g.call(method, path, who, body, headers...)
	var fields map[string]any
	if err := json.Unmarshal([]byte(text), &fields); err != nil {
		g.t.Fatalf("%s %s: %d %s: %v", method, path, status, text, err)
	}
	delete(fields, "request_id")
	out, err := json.Marshal(fields)
	if err != nil {
		g.t.Fatal(err)
	}
	return strconv.Itoa(status) + " " + string(out)
}

// A refusal tells nothing: its answer, but for the id of the request, is the answer for an Organization that does not exist, and a
// refused caller is told the same about a repository that exists and one that does not.
func TestARefusedGitOperationAnswersAsAnOrganizationThatDoesNotExist(t *testing.T) {
	g := startGitRoles(t)
	const missing = "/v1/organizations/nonesuch/git/repositories"
	for _, c := range []struct {
		what, method, path, body string
		headers                  []string
		denied, missingOrg       string // who is refused, and who asks of the Organization that does not exist
	}{
		{"a read of the repositories", "GET", repos, "", nil, outsider, outsider},
		{"a read of a repository", "GET", repos + "/payments", "", nil, outsider, maintainer},
		{"a creation", "POST", repos, `{"name":"refused"}`, []string{"Idempotency-Key", "key-refused-answer"}, viewer, maintainer},
		{"a change", "PATCH", repos + "/payments", `{"archived":true}`, []string{"If-Match", "*"}, developer, maintainer},
	} {
		want := g.problem(c.method, strings.Replace(c.path, repos, missing, 1), c.missingOrg, c.body, c.headers...)
		if got := g.problem(c.method, c.path, c.denied, c.body, c.headers...); got != want || !strings.HasPrefix(got, "404 ") {
			t.Errorf("%s by a caller without the permission: %s\nthe same for an Organization that does not exist: %s", c.what, got, want)
		}
		if c.path != repos {
			other := strings.Replace(c.path, "/payments", "/nosuch", 1)
			if got := g.problem(c.method, other, c.denied, c.body, c.headers...); got != want {
				t.Errorf("%s of a repository that does not exist, by a caller without the permission: %s\nthe same for an Organization that does not exist: %s", c.what, got, want)
			}
		}
	}
	g.stop()
	<-g.done
}

// Visibility has a permission of its own: a maintainer, who changes everything else, is refused it and the repository stays
// private; the one who holds git.visibility sets it; a creation takes no other value than private, and a change no longer
// carries the field.
func TestTheVisibilityNeedsItsOwnPermissionAndNeitherCreateNorChangeSetsIt(t *testing.T) {
	g := startGitRoles(t)
	visibility := func(who, value string) int {
		g.t.Helper()
		_, _, header := g.call("GET", repos+"/payments", visibilityOwner, "")
		status, _, _ := g.call("PUT", repos+"/payments/visibility", who, `{"visibility":"`+value+`"}`, "If-Match", header.Get("ETag"))
		return status
	}
	if status := visibility(maintainer, "public"); status != 404 {
		t.Errorf("visibility set by a maintainer: %d, want 404 (refused as a missing operation)", status)
	}
	if status, body, _ := g.call("GET", repos+"/payments", visibilityOwner, ""); status != 200 || !strings.Contains(body, `"visibility":"private"`) {
		t.Errorf("the repository after the refusal: %d %s", status, body)
	}
	if status := visibility(visibilityOwner, "public"); status != 422 {
		t.Errorf("public where the Organization does not allow it: %d, want 422", status)
	}
	testlib.Seed(t, g.setup.url, g.acme.ID(), script(t, "allow_public.sql"))
	if status := visibility(visibilityOwner, "public"); status != 200 {
		t.Errorf("visibility set by the one who holds git.visibility: %d", status)
	}
	if status, body, _ := g.call("GET", repos+"/payments", visibilityOwner, ""); status != 200 || !strings.Contains(body, `"visibility":"public"`) {
		t.Errorf("the repository after the change: %d %s", status, body)
	}
	if status, _, _ := g.call("POST", repos, developer, `{"name":"open","visibility":"public"}`, "Idempotency-Key", "key-open"); status < 400 || status >= 500 {
		t.Errorf("a repository made public: %d, want a refusal", status)
	}
	if status, _, _ := g.call("PATCH", repos+"/payments", maintainer, `{"visibility":"private"}`, "If-Match", "*"); status < 400 || status >= 500 {
		t.Errorf("a change that names the visibility: %d, want a refusal", status)
	}
	if !slices.Contains(*g.asked, "gitSetRepositoryVisibility git.visibility") {
		t.Errorf("the authorizer was never asked for git.visibility: %q", *g.asked)
	}
	g.stop()
	<-g.done
}
