package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The callers of the tests of places, beside the developer of the Git module's tests: one who may make repositories and not place
// them, one who manages Projects, and one who reads Projects and no repository.
const (
	maker    = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a71"
	steward  = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a72"
	reporter = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a73"
)

const projectsOfAcme = "/v1/organizations/acme/projects"

type placedServer struct {
	*running
	// git is the address of the Git transport.
	git  string
	acme tenancy.Organization
}

func startPlaced(t *testing.T) *placedServer {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	listen := freeAddress(t)
	s := newSetup(t)
	s.args = append(s.args, "-git-listen", listen, "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"), "-git-public-url", publicGitURL)
	_, acme := seedOrganization(t, s, nil)
	reads := []string{"project.read", "git.read", "pipelines.read", "stations.read"}
	r := launch(ctx, t, s, wiring{gitRunner: gitRunner{clk: gitDoorClock{}}, clock: gitDoorClock{}, authenticator: bearer{}, authorizer: holds{asked: new([]string), byCaller: map[string][]string{
		developer: append([]string{"git.create", "pipelines.create", "project.place"}, reads...),
		maker:     append([]string{"git.create", "pipelines.create"}, reads...),
		steward:   append([]string{"git.create", "git.admin", "git.visibility", "git.purge", "project_settings.manage", "stations.manage", "project.place", "project.create", "project.manage"}, reads...),
		reporter:  {"project.read"},
	}}}, stop)
	t.Cleanup(func() {
		r.stop()
		<-r.done
	})
	return &placedServer{running: r, git: listen, acme: acme}
}

// send makes a request with a key of its own and reads the answer's fields.
func (p *placedServer) send(method, path, who, body string, headers ...string) (int, map[string]any) {
	p.t.Helper()
	if method == http.MethodPost {
		headers = append(headers, "Idempotency-Key", uuid.NewString())
	}
	status, text, _ := p.call(method, path, who, body, headers...)
	out := map[string]any{}
	if strings.HasPrefix(text, "{") {
		if err := json.Unmarshal([]byte(text), &out); err != nil {
			p.t.Fatalf("%s %s: %s: %v", method, path, text, err)
		}
	}
	return status, out
}

// expect sends a request and fails the test unless it is answered with the status.
func (p *placedServer) expect(want int, method, path, who, body string, headers ...string) map[string]any {
	p.t.Helper()
	status, out := p.send(method, path, who, body, headers...)
	if status != want {
		p.t.Fatalf("%s %s by %s: %d %v, want %d", method, path, who[len(who)-2:], status, out, want)
	}
	return out
}

// text is the field of an answer that holds text.
func (p *placedServer) text(out map[string]any, field string) string {
	p.t.Helper()
	s, ok := out[field].(string)
	if !ok || s == "" {
		p.t.Fatalf("the answer has no %s: %v", field, out)
	}
	return s
}

// held are the names of the resources of a Project as a caller sees them.
func (p *placedServer) held(project, who string) string {
	p.t.Helper()
	out := p.expect(200, "GET", projectsOfAcme+"/"+project+"/resources", who, "")
	items, ok := out["items"].([]any)
	if !ok {
		p.t.Fatalf("no items: %v", out)
	}
	var names []string
	for _, item := range items {
		fields, isObject := item.(map[string]any)
		if !isObject {
			p.t.Fatalf("an item is not an object: %v", item)
		}
		names = append(names, p.text(fields, "name"))
	}
	return strings.Join(names, " ")
}

func TestARepositoryIsMadeInAProjectMovedAndRemovedWithItsPlace(t *testing.T) {
	p := startPlaced(t)
	payments := p.text(p.expect(201, "POST", projectsOfAcme, steward, `{"name":"payments"}`), "id")
	var home string
	listed, ok := p.expect(200, "GET", projectsOfAcme, steward, "")["items"].([]any)
	if !ok {
		t.Fatal("no Projects are listed")
	}
	for _, item := range listed {
		if fields, isObject := item.(map[string]any); isObject && fmt.Sprint(fields["default"]) == "true" {
			home = p.text(fields, "id")
		}
	}

	// Making one takes git.create; naming a Project takes project.place besides.
	p.expect(201, "POST", repos, maker, `{"name":"loose"}`)
	p.expect(403, "POST", repos, maker, `{"name":"refused","project":"`+payments+`"}`)
	p.expect(422, "POST", repos, developer, `{"name":"nowhere","project":"`+uuid.NewString()+`"}`)
	id := p.text(p.expect(201, "POST", repos, developer, `{"name":"ledger","project":"`+payments+`"}`), "id")
	if got := p.held(payments, steward); got != "ledger" {
		t.Errorf("the Project holds %q", got)
	}
	if got := p.held(home, steward); !strings.Contains(got, "loose") || strings.Contains(got, "refused") || strings.Contains(got, "nowhere") {
		t.Errorf("the default Project holds %q", got)
	}
	// A caller who may not read repositories is shown none of them, by any way of asking.
	if got := p.held(payments, reporter); got != "" {
		t.Errorf("a caller without git.read sees %q", got)
	}
	got := p.expect(200, "GET", projectsOfAcme+"/"+payments+"/resources?kind=git.repository", reporter, "")
	if items, isList := got["items"].([]any); !isList || len(items) != 0 {
		t.Errorf("a caller without git.read sees %v", got)
	}

	// Moving takes project.manage.
	move := `{"resources":["` + id + `"],"to":"` + home + `"}`
	p.expect(404, "POST", projectsOfAcme+"/"+payments+"/resources/move", developer, move)
	p.expect(200, "POST", projectsOfAcme+"/"+payments+"/resources/move", steward, move)
	if got := p.held(payments, steward); got != "" {
		t.Errorf("after the move the Project holds %q", got)
	}

	// Removed for good, it holds no place.
	trashed := p.expect(200, "DELETE", repos+"/ledger", steward, "", "If-Match", "*")
	p.expect(204, "POST", "/v1/organizations/acme/git/trash/"+id+"/purge", steward, `{"confirm":"ledger"}`, "If-Match", p.text(trashed, "etag"))
	if got := p.held(home, steward); strings.Contains(got, "ledger") {
		t.Errorf("a purged repository is still held: %q", got)
	}
}

func TestAPipelineIsMadeInItsRepositorysProjectAndGoesWhereThatGoes(t *testing.T) {
	p := startPlaced(t)
	payments := p.text(p.expect(201, "POST", projectsOfAcme, steward, `{"name":"payments"}`), "id")
	ledger := p.text(p.expect(201, "POST", projectsOfAcme, steward, `{"name":"ledger"}`), "id")
	p.expect(201, "POST", "/v1/organizations/acme/station-pools", steward, `{"name":"builders"}`)
	repository := p.text(p.expect(201, "POST", repos, developer, `{"name":"service","project":"`+payments+`"}`), "id")
	const pipelinesOfAcme = "/v1/organizations/acme/pipelines"
	body := func(name, rest string) string {
		return `{"name":"` + name + `","repository_url":"` + publicGitURL + `/acme/service.git"` + rest + `}`
	}

	// Naming a Project takes project.place; with none the pipeline is where its repository is, linked by its id or by its address on
	// this server. One of a repository elsewhere is in no repository's Project.
	p.expect(403, "POST", pipelinesOfAcme, maker, body("refused", `,"project":"`+payments+`"`))
	p.expect(201, "POST", pipelinesOfAcme, maker, body("build", `,"repository_id":"`+repository+`"`))
	p.expect(201, "POST", pipelinesOfAcme, developer, body("nightly", ""))
	p.expect(201, "POST", pipelinesOfAcme, developer, `{"name":"elsewhere","repository_url":"https://git.example.com/acme/service.git"}`)
	held := func(project string) string {
		names := strings.Fields(p.held(project, steward))
		slices.Sort(names)
		return strings.Join(names, " ")
	}
	if got := held(payments); got != "build nightly service" {
		t.Errorf("the Project holds %q", got)
	}

	// The repository moves and its pipelines go with it.
	p.expect(200, "POST", projectsOfAcme+"/"+payments+"/resources/move", steward, `{"resources":["`+repository+`"],"to":"`+ledger+`"}`)
	if got := held(ledger); got != "build nightly service" {
		t.Errorf("after the move the Project holds %q", got)
	}
	if got := held(payments); got != "" {
		t.Errorf("after the move the Project left holds %q", got)
	}
}

// anonymous is what a fetch with no sign-in is answered for a repository of acme.
func (p *placedServer) anonymous(ctx context.Context, name string) int {
	p.t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+p.git+"/acme/"+name+".git/info/refs?service=git-upload-pack", nil)
	if err != nil {
		p.t.Fatal(err)
	}
	res, err := p.client.Do(ctx, req)
	if err != nil {
		p.t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil {
		p.t.Fatal(err)
	}
	return res.StatusCode
}

// setVisibility sets who may read a repository of acme.
func (p *placedServer) setVisibility(name, visibility string) {
	p.t.Helper()
	p.expect(200, "PUT", repos+"/"+name+"/visibility", steward, `{"visibility":"`+visibility+`"}`, "If-Match", p.etag(name))
}

// expectAnonymous holds which of the repositories anyone may fetch: open alone of the three.
func (p *placedServer) expectAnonymous(when string, open bool) {
	p.t.Helper()
	for name, want := range map[string]bool{"open": open, "shared": false, "secret": false} {
		if status := p.anonymous(p.t.Context(), name); (status == http.StatusOK) != want {
			p.t.Errorf("%s, an anonymous fetch of %s: %d", when, name, status)
		}
	}
}

// allowPublic turns the Organization's say over public resources on or off.
func (p *placedServer) allowPublic(allow bool) {
	p.t.Helper()
	const settings = "/v1/organizations/acme/project-settings"
	status, _, header := p.call("GET", settings, steward, "")
	if status != http.StatusOK {
		p.t.Fatalf("read the settings: %d", status)
	}
	p.expect(200, "PUT", settings, steward, `{"max_depth":8,"allow_public":`+strconv.FormatBool(allow)+`}`, "If-Match", header.Get("ETag"))
}

// A public repository is read by anyone while the Organization allows public resources, before it has a place (as an earlier build
// left it) by its own row alone, and after it has one by its row and that setting. A private or internal one never is.
func TestOnlyAPublicRepositoryIsFetchedWithNoSignInWhileTheOrganizationAllowsIt(t *testing.T) {
	p := startPlaced(t)
	p.expect(201, "POST", repos, steward, `{"name":"early"}`)
	p.expect(422, "PUT", repos+"/early/visibility", steward, `{"visibility":"public"}`, "If-Match", p.etag("early"))
	p.allowPublic(true)
	// All three are public while the server's own job makes them on its disk, so that their arrival can be seen: the transport
	// answers one once it is there. Then two are what they should be.
	for _, name := range []string{"open", "shared", "secret"} {
		p.expect(201, "POST", repos, steward, `{"name":"`+name+`"}`)
		p.setVisibility(name, "public")
	}
	p.expectOnDisk("open", "shared", "secret")
	p.setVisibility("shared", "internal")
	p.setVisibility("secret", "private")
	p.expectAnonymous("allowed", true)
	// A Project's list shows a private one to whoever may read repositories, as Git's list does, and none to who may not; one in the
	// trash is in neither list.
	home := projects.DefaultID(p.acme.ID()).String()
	if got := p.held(home, developer); !strings.Contains(got, "secret") {
		t.Errorf("a reader of repositories sees %q in the Project", got)
	}
	if got := p.held(home, reporter); got != "" {
		t.Errorf("a caller without git.read sees %q", got)
	}
	p.expect(200, "DELETE", repos+"/shared", steward, "", "If-Match", "*")
	if got := p.held(home, developer); strings.Contains(got, "shared") {
		t.Errorf("one in the trash is still listed: %q", got)
	}
	p.allowPublic(false)
	p.expectAnonymous("switched off", false)

	// What an earlier build made has no place, and is what its row says until the pass gives it one.
	testlib.Seed(t, p.setup.url, p.acme.ID(), script(t, "forget_places.sql"))
	p.expectAnonymous("before the pass", true)
}

// etag is the ETag of a repository of acme as it is read now.
func (p *placedServer) etag(name string) string {
	p.t.Helper()
	status, body, header := p.call("GET", repos+"/"+name, steward, "")
	if status != http.StatusOK {
		p.t.Fatalf("read %s: %d %s", name, status, body)
	}
	return header.Get("ETag")
}

// expectOnDisk waits until the Git transport answers each of the public repositories.
func (p *placedServer) expectOnDisk(names ...string) {
	p.t.Helper()
	ctx, cancel := context.WithTimeout(p.t.Context(), 30*time.Second)
	defer cancel()
	left := names
	if err := wait.Every(ctx, 50*time.Millisecond, func(ctx context.Context) {
		for len(left) > 0 && p.anonymous(ctx, left[0]) == http.StatusOK {
			left = left[1:]
		}
		if len(left) == 0 {
			cancel()
		}
	}); err != nil && len(left) > 0 && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		p.t.Fatal(err)
	}
	if len(left) > 0 {
		p.t.Fatalf("%v were not on the server's disk in 30 seconds", left)
	}
}

// script is the text of a script of testdata.
func script(t *testing.T, name string) string {
	t.Helper()
	text, err := fs.ReadFile(os.DirFS("testdata"), name)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}
