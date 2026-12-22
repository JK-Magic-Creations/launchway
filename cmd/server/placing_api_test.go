package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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
}

func startPlaced(t *testing.T) *placedServer {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	s := prepared(t, "-git-listen", freeAddress(t), "-git-root", privateRoot(t), "-git-binary", testlib.NeedTool(t, "git"))
	reads := []string{"project.read", "git.read", "pipelines.read", "stations.read"}
	r := launch(ctx, t, s, wiring{gitRunner: versionRunner{}, clock: gitDoorClock{}, authenticator: bearer{}, authorizer: holds{asked: new([]string), byCaller: map[string][]string{
		developer: append([]string{"git.create", "pipelines.create", "project.place"}, reads...),
		maker:     append([]string{"git.create", "pipelines.create"}, reads...),
		steward:   append([]string{"git.create", "git.admin", "git.purge", "stations.manage", "project.place", "project.create", "project.manage"}, reads...),
		reporter:  {"project.read"},
	}}}, stop)
	t.Cleanup(func() {
		r.stop()
		<-r.done
	})
	return &placedServer{running: r}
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
	repository := p.text(p.expect(201, "POST", repos, developer, `{"name":"api","project":"`+payments+`"}`), "id")
	const pipelinesOfAcme = "/v1/organizations/acme/pipelines"
	body := func(name, rest string) string {
		return `{"name":"` + name + `","repository_url":"https://git.example.com/acme/api.git"` + rest + `}`
	}

	// Naming a Project takes project.place; with none the pipeline is where its repository is.
	p.expect(403, "POST", pipelinesOfAcme, maker, body("refused", `,"project":"`+payments+`"`))
	p.expect(201, "POST", pipelinesOfAcme, maker, body("build", `,"repository_id":"`+repository+`"`))
	p.expect(201, "POST", pipelinesOfAcme, developer, body("nightly", ""))
	if got := p.held(payments, steward); got != "api build" && got != "build api" {
		t.Errorf("the Project holds %q", got)
	}

	// The repository moves and its pipeline goes with it.
	p.expect(200, "POST", projectsOfAcme+"/"+payments+"/resources/move", steward, `{"resources":["`+repository+`"],"to":"`+ledger+`"}`)
	if got := p.held(ledger, steward); got != "api build" && got != "build api" {
		t.Errorf("after the move the Project holds %q", got)
	}
	if got := p.held(payments, steward); got != "" {
		t.Errorf("after the move the Project left holds %q", got)
	}
}
