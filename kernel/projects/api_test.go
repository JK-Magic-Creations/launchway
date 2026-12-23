package projects_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// bearer authenticates a caller named by a uuid in the Authorization header, as a token would.
type bearer struct{}

func (bearer) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	if text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		if id, err := uuid.Parse(text); err == nil {
			return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
		}
	}
	return api.Principal{}, api.ErrUnauthenticated
}

// reader is a caller who holds every permission but project.manage.
var reader = uuid.MustParse("0192a3b4-1111-7000-8000-000000000002")

// allowed lets every caller do everything but, for the reader, manage Projects: the checks of rights are the access part's, tested
// there.
type allowed struct{}

func (allowed) Authorize(_ context.Context, r api.AuthzRequest) error {
	if r.Principal.ID == reader && r.Permission == "project.manage" {
		return api.ErrDenied
	}
	return nil
}

// apiWorld is the part served over HTTP, for two Organizations.
type apiWorld struct {
	t     *testing.T
	ts    *httptest.Server
	svc   *projects.Service
	mem   *recordtest.MemoryRecorder
	scope tenancy.Scope
	units *work.Checker
}

func newAPIWorld(t *testing.T, change ...func(*projects.Config)) *apiWorld {
	t.Helper()
	cell := wall.NewCell(t)
	keys := crypttest.New(t)
	var acme tenancy.Scope
	for _, slug := range []string{"acme", "other"} {
		scope := wall.NewOrganization(t, cell, slug)
		crypttest.Provision(t, keys, scope)
		if slug == "acme" {
			acme = scope
		}
	}
	clk := clock.NewFake(start())
	mem := recordtest.Memory(entry.WithClock(clk))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	cfg := projects.Config{Recorder: mem, Clock: clk, Kinds: map[string][]projects.KindDecl{pingModule: {{Name: thing, Explain: "A thing the ping module keeps."}}}}
	for _, c := range change {
		c(&cfg)
	}
	svc, err := projects.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: []api.Module{svc}, Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: bearer{}, Authorizer: allowed{},
		Clock: clk, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: mem, Crypt: keys,
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &apiWorld{t: t, ts: ts, svc: svc, mem: mem, scope: acme, units: wall.Checker(t, cell)}
}

// reply is an answer of the server.
type reply struct {
	status int
	header http.Header
	body   []byte
}

func (r reply) into(t *testing.T, v any) {
	t.Helper()
	if err := json.Unmarshal(r.body, v); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
}

func (r reply) code() string {
	var p struct {
		Code string `json:"code"`
	}
	if json.Unmarshal(r.body, &p) != nil {
		return ""
	}
	return p.Code
}

func (w *apiWorld) do(method, path string, body any, header ...string) reply {
	w.t.Helper()
	var in io.Reader
	if body != nil {
		text, err := json.Marshal(body)
		if err != nil {
			w.t.Fatal(err)
		}
		in = bytes.NewReader(text)
	}
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.ts.URL+path, in)
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+person.String())
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := w.ts.Client().Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			w.t.Error(cerr)
		}
	}()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: text}
}

const base = "/v1/organizations/acme"

// apiTree is the Projects the API test makes: platform, api below it, and x.
type apiTree struct{ plat, api1, x projects.ProjectJSON }

func TestTheProjectsOfAnOrganizationAreServedOverTheAPI(t *testing.T) {
	w := newAPIWorld(t)
	var tree apiTree
	tree.plat, tree.api1 = w.makeProjects(t)
	w.changeFromTheVersionRead(t, tree)
	w.x(t, &tree)
	w.moveAndMoveBack(t, tree)
	w.listAndPage(t, tree)
	w.archiveAndDelete(t, tree)
	// Another Organization sees none of it.
	if r := w.do("GET", "/v1/organizations/other/projects/"+tree.x.ID.String(), nil); r.status != 404 {
		t.Errorf("another Organization's Project: %d %s", r.status, r.body)
	}
	if r := w.do("GET", "/v1/organizations/other/project-path?path=core", nil); r.status != 404 {
		t.Errorf("another Organization's path: %d %s", r.status, r.body)
	}
}

// makeProjects lists the default Project of a new Organization and makes platform, with a retry, and api below it.
func (w *apiWorld) makeProjects(t *testing.T) (plat, api1 projects.ProjectJSON) {
	t.Helper()
	var page projects.ProjectPage
	w.do("GET", base+"/projects", nil).into(t, &page)
	if len(page.Items) != 1 || !page.Items[0].Default || page.Items[0].Path != projects.DefaultName {
		t.Fatalf("a new Organization lists its default Project: %+v", page)
	}
	made := w.do("POST", base+"/projects", map[string]any{"name": "platform"}, "Idempotency-Key", "make-platform-1")
	made.into(t, &plat)
	if made.status != 201 || made.header.Get("ETag") == "" || made.header.Get("Location") != base+"/projects/"+plat.ID.String() || plat.Path != "platform" || plat.Parent != nil {
		t.Fatalf("made: %d %v %s", made.status, made.header, made.body)
	}
	again := w.do("POST", base+"/projects", map[string]any{"name": "platform"}, "Idempotency-Key", "make-platform-1")
	if again.status != 201 || !bytes.Equal(again.body, made.body) {
		t.Errorf("a retry with the same key: %d %s", again.status, again.body)
	}
	if r := w.do("POST", base+"/projects", map[string]any{"name": "platform"}); r.status != 409 || r.code() != "already_exists" {
		t.Errorf("the same path again: %d %s", r.status, r.body)
	}
	return plat, w.makeChild(t, plat)
}

// makeChild makes api below a Project, and holds a name outside the grammar to a refusal.
func (w *apiWorld) makeChild(t *testing.T, plat projects.ProjectJSON) (api1 projects.ProjectJSON) {
	t.Helper()
	w.do("POST", base+"/projects", map[string]any{"name": "api", "parent": plat.ID}).into(t, &api1)
	if api1.Path != "platform/api" || api1.Depth != 2 || api1.Parent == nil || *api1.Parent != plat.ID {
		t.Fatalf("a child: %+v", api1)
	}
	if r := w.do("POST", base+"/projects", map[string]any{"name": "Bad Name"}); r.status != 400 && r.status != 422 {
		t.Errorf("a name outside the grammar: %d %s", r.status, r.body)
	}
	return api1
}

// changeFromTheVersionRead reads platform, and renames it only from the version read.
func (w *apiWorld) changeFromTheVersionRead(t *testing.T, tree apiTree) {
	t.Helper()
	path := base + "/projects/" + tree.plat.ID.String()
	got := w.do("GET", path, nil)
	tag := got.header.Get("ETag")
	if got.status != 200 || tag == "" {
		t.Fatalf("read: %d %s", got.status, got.body)
	}
	if r := w.do("PATCH", path, map[string]any{"name": "core"}); r.status != 428 {
		t.Errorf("a change with no If-Match: %d %s", r.status, r.body)
	}
	if r := w.do("PATCH", path, map[string]any{"name": "core"}, "If-Match", `"stale"`); r.status != 412 {
		t.Errorf("a change from another version: %d %s", r.status, r.body)
	}
	renamed := w.do("PATCH", path, map[string]any{"name": "core"}, "If-Match", tag)
	if renamed.status != 200 || renamed.header.Get("ETag") == tag {
		t.Fatalf("renamed: %d %s", renamed.status, renamed.body)
	}
	var found projects.ProjectJSON
	w.do("GET", base+"/project-path?path=platform/api", nil).into(t, &found)
	if found.ID != tree.api1.ID || found.Path != "core/api" {
		t.Errorf("the old path: %+v", found)
	}
}

// x makes the Project x at the top.
func (w *apiWorld) x(t *testing.T, tree *apiTree) {
	t.Helper()
	w.do("POST", base+"/projects", map[string]any{"name": "x"}).into(t, &tree.x)
}

// etag reads the version of a Project.
func (w *apiWorld) etag(id uuid.UUID) string {
	return w.do("GET", base+"/projects/"+id.String(), nil).header.Get("ETag")
}

// moveAndMoveBack moves api below x and then to the top, with null.
func (w *apiWorld) moveAndMoveBack(t *testing.T, tree apiTree) {
	t.Helper()
	path := base + "/projects/" + tree.api1.ID.String()
	var moved projects.ProjectJSON
	r := w.do("PATCH", path, map[string]any{"parent": tree.x.ID}, "If-Match", w.etag(tree.api1.ID))
	if r.status != 200 {
		t.Fatalf("moved: %d %s", r.status, r.body)
	}
	r.into(t, &moved)
	if moved.Path != "x/api" {
		t.Errorf("moved: %+v", moved)
	}
	moved = projects.ProjectJSON{}
	w.do("PATCH", path, map[string]any{"top": true}, "If-Match", w.etag(tree.api1.ID)).into(t, &moved)
	if moved.Path != "api" || moved.Parent != nil {
		t.Errorf("to the top: %+v", moved)
	}
}

// listAndPage searches by prefix and reads two pages of the top.
func (w *apiWorld) listAndPage(t *testing.T, tree apiTree) {
	t.Helper()
	var page, second projects.ProjectPage
	w.do("GET", base+"/projects?prefix=c", nil).into(t, &page)
	if len(page.Items) != 1 || page.Items[0].Path != "core" {
		t.Errorf("prefix c: %+v", page.Items)
	}
	if r := w.do("GET", base+"/projects?prefix=c&parent="+tree.x.ID.String(), nil); r.status != 422 {
		t.Errorf("parent and prefix at once: %d %s", r.status, r.body)
	}
	w.do("GET", base+"/projects?limit=2", nil).into(t, &page)
	if len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("a first page: %+v", page)
	}
	w.do("GET", base+"/projects?limit=2&cursor="+*page.NextCursor, nil).into(t, &second)
	if len(second.Items) != 2 || second.Items[0].Path <= page.Items[1].Path {
		t.Errorf("the next page: %+v after %+v", second.Items, page.Items)
	}
}

// archiveAndDelete archives x, which freezes it, and deletes only what is empty, never the default Project.
func (w *apiWorld) archiveAndDelete(t *testing.T, tree apiTree) {
	t.Helper()
	var arch projects.ProjectJSON
	w.do("PATCH", base+"/projects/"+tree.x.ID.String(), map[string]any{"archived": true}, "If-Match", w.etag(tree.x.ID)).into(t, &arch)
	if arch.State != projects.StateArchived || !arch.Frozen {
		t.Errorf("archived: %+v", arch)
	}
	if r := w.do("POST", base+"/projects", map[string]any{"name": "in", "parent": tree.x.ID}); r.status != 409 || r.code() != "project_archived" {
		t.Errorf("a child of an archived Project: %d %s", r.status, r.body)
	}
	w.do("POST", base+"/projects", map[string]any{"name": "kid", "parent": tree.plat.ID})
	if r := w.do("DELETE", base+"/projects/"+tree.plat.ID.String(), nil); r.status != 409 || r.code() != "project_not_empty" {
		t.Errorf("a Project with a child: %d %s", r.status, r.body)
	}
	if r := w.do("DELETE", base+"/projects/"+tree.plat.ID.String()+"?recursive=true", nil); r.status != 204 {
		t.Errorf("recursive: %d %s", r.status, r.body)
	}
	def := projects.DefaultID(uuid.Nil)
	var page projects.ProjectPage
	w.do("GET", base+"/projects?prefix=default", nil).into(t, &page)
	if len(page.Items) == 1 {
		def = page.Items[0].ID
	}
	if r := w.do("DELETE", base+"/projects/"+def.String(), nil); r.status != 409 || r.code() != "default_project" {
		t.Errorf("the default Project: %d %s", r.status, r.body)
	}
}

func TestTheOrganizationsSettingsOfItsProjectsAreChangedFromTheVersionRead(t *testing.T) {
	w := newAPIWorld(t)
	got := w.do("GET", base+"/project-settings", nil)
	var st projects.SettingsJSON
	got.into(t, &st)
	if st.MaxDepth != projects.DefaultDepth || st.DepthCeiling != projects.DefaultDepthCeiling || st.AllowPublic {
		t.Fatalf("the defaults: %+v", st)
	}
	tag := got.header.Get("ETag")
	if r := w.do("PUT", base+"/project-settings", map[string]any{"max_depth": 99, "allow_public": false}, "If-Match", tag); r.status != 400 && r.status != 422 {
		t.Errorf("above the ceiling: %d %s", r.status, r.body)
	}
	if r := w.do("PUT", base+"/project-settings", map[string]any{"max_depth": 17, "allow_public": false}, "If-Match", tag); r.status != 422 {
		t.Errorf("above the installation's ceiling: %d %s", r.status, r.body)
	}
	set := w.do("PUT", base+"/project-settings", map[string]any{"max_depth": 3, "allow_public": true}, "If-Match", tag)
	set.into(t, &st)
	if set.status != 200 || st.MaxDepth != 3 || !st.AllowPublic {
		t.Fatalf("set: %d %s", set.status, set.body)
	}
	if r := w.do("PUT", base+"/project-settings", map[string]any{"max_depth": 4, "allow_public": true}, "If-Match", tag); r.status != 412 {
		t.Errorf("from the old version: %d %s", r.status, r.body)
	}
}

// place registers a thing of the ping module in a Project of the first Organization.
func (w *apiWorld) place(id, project uuid.UUID) { w.placeAs(id, project, projects.VisibilityPrivate) }

func (w *apiWorld) placeAs(id, project uuid.UUID, visibility string) {
	w.t.Helper()
	err := w.mem.InOrg(actortest.User(w.t.Context(), person, uuid.New()), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, perr := w.svc.Place(ctx, tx, w.scope, pingModule, thing, id, project, visibility)
		return perr
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// The resources a Project holds are listed in pages, of every module or of one kind, and a person moves one to another Project: the
// route names the Project it is in, the Project it goes to must not be archived, and another Organization's resource is not found.
func TestTheResourcesOfAProjectAreListedAndMovedOverTheAPI(t *testing.T) {
	w := newAPIWorld(t)
	home := projects.DefaultID(w.scope.Organization().ID())
	var folder projects.ProjectJSON
	w.do("POST", base+"/projects", map[string]any{"name": "folder"}).into(t, &folder)
	ids := []uuid.UUID{uuid.New(), uuid.New(), uuid.New()}
	for _, id := range ids {
		w.place(id, home)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	list := base + "/projects/" + home.String() + "/resources"
	w.listPages(t, list, ids)
	w.listedToAnotherOrganization(t, home, folder.ID)
	w.moveResources(t, home, folder, ids)
	var left, right projects.ResourcePage
	w.do("GET", list, nil).into(t, &left)
	w.do("GET", base+"/projects/"+folder.ID.String()+"/resources", nil).into(t, &right)
	if len(left.Items) != 2 || len(right.Items) != 1 || right.Items[0].ID != ids[0] {
		t.Errorf("after the moves: %d here, %+v there", len(left.Items), right.Items)
	}
}

// listedToAnotherOrganization asks for the first Organization's Projects under the second's name: neither is found there, and no
// answer carries a resource of the first.
func (w *apiWorld) listedToAnotherOrganization(t *testing.T, projectsOfAcme ...uuid.UUID) {
	t.Helper()
	for _, project := range projectsOfAcme {
		r := w.do("GET", "/v1/organizations/other/projects/"+project.String()+"/resources", nil)
		if r.status != 404 || strings.Contains(string(r.body), "ping.thing") {
			t.Errorf("another Organization lists the resources of %s: %d %s", project, r.status, r.body)
		}
	}
}

// listPages reads the resources of the home Project in pages of two, of one kind, and with a kind or a Project that is wrong.
func (w *apiWorld) listPages(t *testing.T, list string, ids []uuid.UUID) {
	t.Helper()
	var first, second projects.ResourcePage
	w.do("GET", list+"?limit=2", nil).into(t, &first)
	if len(first.Items) != 2 || first.NextCursor == nil || first.Items[0].Kind != "ping.thing" || first.Items[0].ID != ids[0] || first.Items[1].ID != ids[1] {
		t.Fatalf("the first page: %+v", first)
	}
	w.do("GET", list+"?limit=2&cursor="+*first.NextCursor, nil).into(t, &second)
	if len(second.Items) != 1 || second.NextCursor != nil || second.Items[0].ID != ids[2] {
		t.Fatalf("the second page: %+v", second)
	}
	var onlyKind projects.ResourcePage
	w.do("GET", list+"?kind=ping.thing", nil).into(t, &onlyKind)
	if len(onlyKind.Items) != 3 {
		t.Fatalf("one kind: %+v", onlyKind)
	}
	if r := w.do("GET", list+"?kind=Bad%20Kind", nil); r.status != 400 && r.status != 422 {
		t.Errorf("a kind outside the grammar: %d %s", r.status, r.body)
	}
	if r := w.do("GET", base+"/projects/"+uuid.New().String()+"/resources", nil); r.status != 404 {
		t.Errorf("the resources of a Project that is not there: %d %s", r.status, r.body)
	}
}

// moveResources moves the first of the resources of the home Project to the folder, and holds every other move to its refusal.
func (w *apiWorld) moveResources(t *testing.T, home uuid.UUID, folder projects.ProjectJSON, ids []uuid.UUID) {
	t.Helper()
	move := func(from, id, to uuid.UUID) reply {
		return w.do("POST", base+"/projects/"+from.String()+"/resources/"+id.String()+"/move", map[string]any{"to": to})
	}
	if r := move(home, ids[0], folder.ID); r.status != 200 {
		t.Fatalf("the move: %d %s", r.status, r.body)
	}
	if r := move(home, ids[0], folder.ID); r.status != 404 {
		t.Errorf("a move from the Project it left: %d %s", r.status, r.body)
	}
	if r := move(folder.ID, ids[0], folder.ID); r.status != 200 {
		t.Errorf("a move to where it is: %d %s", r.status, r.body)
	}
	if r := move(home, ids[1], uuid.New()); r.status != 404 {
		t.Errorf("a move to a Project that is not there: %d %s", r.status, r.body)
	}
	if r := w.do("POST", "/v1/organizations/other/projects/"+home.String()+"/resources/"+ids[1].String()+"/move", map[string]any{"to": folder.ID}); r.status != 404 {
		t.Errorf("another Organization moves it: %d %s", r.status, r.body)
	}
	yes := true
	if r := w.do("PATCH", base+"/projects/"+folder.ID.String(), map[string]any{"archived": yes}, "If-Match", w.do("GET", base+"/projects/"+folder.ID.String(), nil).header.Get("ETag")); r.status != 200 {
		t.Fatalf("archive: %d %s", r.status, r.body)
	}
	if r := move(home, ids[1], folder.ID); r.status != 409 || r.code() != "project_archived" {
		t.Errorf("a move into an archived Project: %d %s", r.status, r.body)
	}
}

// A private resource is left out of the listing of a caller who may not manage Projects, before the page is taken: the page is as full
// as what the caller may see, and nothing in the answer counts or names the ones left out. A caller who manages sees all.
func TestAPrivateResourceIsLeftOutOfTheListingOfThoseWhoDoNotManage(t *testing.T) {
	w := newAPIWorld(t)
	home := projects.DefaultID(w.scope.Organization().ID())
	hidden, shown := uuid.New(), []uuid.UUID{uuid.New(), uuid.New()}
	w.place(hidden, home)
	for _, id := range shown {
		w.placeAs(id, home, projects.VisibilityOrganization)
	}
	list := base + "/projects/" + home.String() + "/resources"
	as := func(who uuid.UUID, query string) projects.ResourcePage {
		var page projects.ResourcePage
		w.do("GET", list+query, nil, "Authorization", "Bearer "+who.String()).into(t, &page)
		return page
	}
	if got := as(person, ""); len(got.Items) != 3 {
		t.Fatalf("a manager sees %d resources, want 3", len(got.Items))
	}
	for _, query := range []string{"", "?limit=2", "?kind=ping.thing&limit=2"} {
		got := as(reader, query)
		ids := []uuid.UUID{}
		for _, item := range got.Items {
			ids = append(ids, item.ID)
		}
		slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		slices.SortFunc(shown, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
		if !slices.Equal(ids, shown) || got.NextCursor != nil {
			t.Errorf("a reader%s sees %v with next %v, want %v and no next", query, ids, got.NextCursor, shown)
		}
	}
}

// A move of several takes those that are followed first, whatever the order of their ids, so a resource that follows one of them
// goes on following; and two equal moves made at once do not wait for each other.
func TestAMoveOfSeveralKeepsWhatFollowsFollowing(t *testing.T) {
	w := newAPIWorld(t)
	home := projects.DefaultID(w.scope.Organization().ID())
	var left, right projects.ProjectJSON
	w.do("POST", base+"/projects", map[string]any{"name": "left"}).into(t, &left)
	w.do("POST", base+"/projects", map[string]any{"name": "right"}).into(t, &right)
	follower, leader := uuid.MustParse("00000000-0000-7000-8000-000000000001"), uuid.MustParse("00000000-0000-7000-8000-000000000002")
	w.place(leader, home)
	if err := w.mem.InOrg(actortest.User(t.Context(), person, uuid.New()), w.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.svc.PlaceFollowing(ctx, tx, w.scope, pingModule, thing, follower, projects.Placement{Follows: leader, Visibility: projects.VisibilityPrivate})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	both := func(from, to uuid.UUID) reply {
		return w.do("POST", base+"/projects/"+from.String()+"/resources/move", map[string]any{"to": to, "resources": []uuid.UUID{follower, leader}})
	}
	if r := both(home, left.ID); r.status != 200 {
		t.Fatalf("the move of both: %d %s", r.status, r.body)
	}
	if r := w.do("POST", base+"/projects/"+left.ID.String()+"/resources/"+leader.String()+"/move", map[string]any{"to": right.ID}); r.status != 200 {
		t.Fatalf("the move of the leader: %d %s", r.status, r.body)
	}
	var held projects.ResourcePage
	w.do("GET", base+"/projects/"+right.ID.String()+"/resources", nil).into(t, &held)
	if len(held.Items) != 2 {
		t.Errorf("the follower did not go with the one it follows: %+v", held.Items)
	}
	from, to := right.ID, left.ID
	for range 8 {
		var replies [2]reply
		var tasks []*spawn.Task
		for i := range replies {
			tasks = append(tasks, spawn.Go(t.Context(), "mover", func(context.Context) error {
				replies[i] = both(from, to)
				return nil
			}))
		}
		for _, task := range tasks {
			if err := task.Wait(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		// The second finds them moved already, or gone from the Project it names; neither is refused for waiting.
		for _, r := range replies {
			if r.status != 200 && r.status != 404 {
				t.Fatalf("one of two equal moves: %d %s", r.status, r.body)
			}
		}
		from, to = to, from
	}
}
