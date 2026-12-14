package projects_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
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

// allowed lets every caller do everything: the checks of rights are the access part's, tested there.
type allowed struct{}

func (allowed) Authorize(context.Context, api.AuthzRequest) error { return nil }

// apiWorld is the part served over HTTP, for two Organizations.
type apiWorld struct {
	t  *testing.T
	ts *httptest.Server
}

func newAPIWorld(t *testing.T) *apiWorld {
	t.Helper()
	cell := wall.NewCell(t)
	keys := crypttest.New(t)
	for _, slug := range []string{"acme", "other"} {
		crypttest.Provision(t, keys, wall.NewOrganization(t, cell, slug))
	}
	clk := clock.NewFake(start())
	mem := recordtest.Memory(entry.WithClock(clk))
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	svc, err := projects.New(projects.Config{Recorder: mem, Clock: clk})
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
	return &apiWorld{t: t, ts: ts}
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
	_ = json.Unmarshal(r.body, &p)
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
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer resp.Body.Close()
	text, err := io.ReadAll(resp.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return reply{status: resp.StatusCode, header: resp.Header, body: text}
}

const base = "/v1/organizations/acme"

func TestTheProjectsOfAnOrganizationAreServedOverTheAPI(t *testing.T) {
	w := newAPIWorld(t)
	var page projects.ProjectPage
	w.do("GET", base+"/projects", nil).into(t, &page)
	if len(page.Items) != 1 || !page.Items[0].Default || page.Items[0].Path != projects.DefaultName {
		t.Fatalf("a new Organization lists its default Project: %+v", page)
	}
	made := w.do("POST", base+"/projects", map[string]any{"name": "platform"}, "Idempotency-Key", "make-platform-1")
	var plat projects.ProjectJSON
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
	var api1 projects.ProjectJSON
	w.do("POST", base+"/projects", map[string]any{"name": "api", "parent": plat.ID}).into(t, &api1)
	if api1.Path != "platform/api" || api1.Depth != 2 || api1.Parent == nil || *api1.Parent != plat.ID {
		t.Fatalf("a child: %+v", api1)
	}
	if r := w.do("POST", base+"/projects", map[string]any{"name": "Bad Name"}); r.status != 400 && r.status != 422 {
		t.Errorf("a name outside the grammar: %d %s", r.status, r.body)
	}
	// Read, and change only from the version read.
	got := w.do("GET", base+"/projects/"+plat.ID.String(), nil)
	tag := got.header.Get("ETag")
	if got.status != 200 || tag == "" {
		t.Fatalf("read: %d %s", got.status, got.body)
	}
	if r := w.do("PATCH", base+"/projects/"+plat.ID.String(), map[string]any{"name": "core"}); r.status != 428 {
		t.Errorf("a change with no If-Match: %d %s", r.status, r.body)
	}
	if r := w.do("PATCH", base+"/projects/"+plat.ID.String(), map[string]any{"name": "core"}, "If-Match", `"stale"`); r.status != 412 {
		t.Errorf("a change from another version: %d %s", r.status, r.body)
	}
	renamed := w.do("PATCH", base+"/projects/"+plat.ID.String(), map[string]any{"name": "core"}, "If-Match", tag)
	if renamed.status != 200 || renamed.header.Get("ETag") == tag {
		t.Fatalf("renamed: %d %s", renamed.status, renamed.body)
	}
	var found projects.ProjectJSON
	w.do("GET", base+"/project-path?path=platform/api", nil).into(t, &found)
	if found.ID != api1.ID || found.Path != "core/api" {
		t.Errorf("the old path: %+v", found)
	}
	// To the top with null, and back below.
	var x projects.ProjectJSON
	w.do("POST", base+"/projects", map[string]any{"name": "x"}).into(t, &x)
	cur := w.do("GET", base+"/projects/"+api1.ID.String(), nil).header.Get("ETag")
	var moved projects.ProjectJSON
	if r := w.do("PATCH", base+"/projects/"+api1.ID.String(), map[string]any{"parent": x.ID}, "If-Match", cur); r.status != 200 {
		t.Fatalf("moved: %d %s", r.status, r.body)
	} else {
		r.into(t, &moved)
	}
	if moved.Path != "x/api" {
		t.Errorf("moved: %+v", moved)
	}
	cur = w.do("GET", base+"/projects/"+api1.ID.String(), nil).header.Get("ETag")
	moved = projects.ProjectJSON{}
	w.do("PATCH", base+"/projects/"+api1.ID.String(), map[string]any{"top": true}, "If-Match", cur).into(t, &moved)
	if moved.Path != "api" || moved.Parent != nil {
		t.Errorf("to the top: %+v", moved)
	}
	// Prefix search and children.
	w.do("GET", base+"/projects?prefix=c", nil).into(t, &page)
	if len(page.Items) != 1 || page.Items[0].Path != "core" {
		t.Errorf("prefix c: %+v", page.Items)
	}
	if r := w.do("GET", base+"/projects?prefix=c&parent="+x.ID.String(), nil); r.status != 422 {
		t.Errorf("parent and prefix at once: %d %s", r.status, r.body)
	}
	w.do("GET", base+"/projects?limit=2", nil).into(t, &page)
	if len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("a first page: %+v", page)
	}
	var second projects.ProjectPage
	w.do("GET", base+"/projects?limit=2&cursor="+*page.NextCursor, nil).into(t, &second)
	if len(second.Items) != 2 || second.Items[0].Path <= page.Items[1].Path {
		t.Errorf("the next page: %+v after %+v", second.Items, page.Items)
	}
	// Archive freezes; delete only what is empty.
	cur = w.do("GET", base+"/projects/"+x.ID.String(), nil).header.Get("ETag")
	var arch projects.ProjectJSON
	w.do("PATCH", base+"/projects/"+x.ID.String(), map[string]any{"archived": true}, "If-Match", cur).into(t, &arch)
	if arch.State != projects.StateArchived || !arch.Frozen {
		t.Errorf("archived: %+v", arch)
	}
	if r := w.do("POST", base+"/projects", map[string]any{"name": "in", "parent": x.ID}); r.status != 409 || r.code() != "project_archived" {
		t.Errorf("a child of an archived Project: %d %s", r.status, r.body)
	}
	w.do("POST", base+"/projects", map[string]any{"name": "kid", "parent": plat.ID})
	if r := w.do("DELETE", base+"/projects/"+plat.ID.String(), nil); r.status != 409 || r.code() != "project_not_empty" {
		t.Errorf("a Project with a child: %d %s", r.status, r.body)
	}
	if r := w.do("DELETE", base+"/projects/"+plat.ID.String()+"?recursive=true", nil); r.status != 204 {
		t.Errorf("recursive: %d %s", r.status, r.body)
	}
	def := projects.DefaultID(uuid.Nil)
	w.do("GET", base+"/projects?prefix=default", nil).into(t, &page)
	if len(page.Items) == 1 {
		def = page.Items[0].ID
	}
	if r := w.do("DELETE", base+"/projects/"+def.String(), nil); r.status != 409 || r.code() != "default_project" {
		t.Errorf("the default Project: %d %s", r.status, r.body)
	}
	// Another Organization sees none of it.
	if r := w.do("GET", "/v1/organizations/other/projects/"+x.ID.String(), nil); r.status != 404 {
		t.Errorf("another Organization's Project: %d %s", r.status, r.body)
	}
	if r := w.do("GET", "/v1/organizations/other/project-path?path=core", nil); r.status != 404 {
		t.Errorf("another Organization's path: %d %s", r.status, r.body)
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
