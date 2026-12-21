package inventory_test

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
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

// The bearer tokens of the tests: an owner who holds every permission of the module, a reader who holds only inventory.read, and a
// token that is a service, not a person.
type callers struct{}

func (callers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	switch token {
	case "reader":
		return api.Principal{ID: bob, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	case "maintainer":
		return api.Principal{ID: carol, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	case "service":
		return api.Principal{ID: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62"), Kind: entry.ActorService, Via: entry.ViaToken}, nil
	}
	return api.Principal{ID: alice, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
}

type roles struct{ held map[uuid.UUID][]string }

func (h roles) Authorize(_ context.Context, req api.AuthzRequest) error {
	if slices.Contains(h.held[req.Principal.ID], req.Permission) {
		return nil
	}
	return api.ErrDenied
}

var carol = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a63")

var held = roles{held: map[uuid.UUID][]string{
	alice: {"inventory.read", "inventory.manage", "inventory.configure"},
	carol: {"inventory.read", "inventory.manage"},
	bob:   {"inventory.read"},
	uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62"): {"inventory.read", "inventory.manage"},
}}

type server struct {
	ts   *httptest.Server
	w    *world
	acme tenancy.Scope
}

func newServer(t *testing.T) *server {
	t.Helper()
	set, started, svc, rec := start(t)
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(time.Now()))...)
	man := inventory.Module{}.Manifest()
	cell, appURL := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: set}, wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	acme := wall.NewOrganization(t, cell, "acme")
	other := wall.NewOrganization(t, cell, "other")
	crypttest.Provision(t, keys, acme)
	crypttest.Provision(t, keys, other)
	if err := api.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: wall.Checker(t, cell, man.Bookkeeping...), Organizations: api.CellOrganizations(cell), Authenticator: callers{}, Authorizer: held,
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)}, Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	w := &world{r: inventory.New(set.Settings(inventory.Name), svc.Units()), svc: svc, set: set, rec: rec, appURL: appURL, settings: cell, a: acme, b: other,
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell, man.Bookkeeping...)}}
	return &server{ts: ts, w: w, acme: acme}
}

type answer struct {
	status int
	etag   string
	body   map[string]any
}

func (s *server) call(t *testing.T, token, org, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/"+org+"/inventory"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := s.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	out := answer{status: res.StatusCode, etag: res.Header.Get("ETag"), body: map[string]any{}}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 && json.Unmarshal(raw, &out.body) != nil {
		out.body = map[string]any{"raw": string(raw)}
	}
	return out
}

func field(body map[string]any, key string) string {
	if v, ok := body[key].(string); ok {
		return v
	}
	return ""
}

func items(body map[string]any) []any {
	if v, ok := body["items"].([]any); ok {
		return v
	}
	return nil
}

func (s *server) owner(t *testing.T, method, path, body string, header ...string) answer {
	t.Helper()
	return s.call(t, "owner", "acme", method, path, body, header...)
}

// The Product routes answer with the status and the ETag the contract names; a second Product with the short name is a conflict.
func TestTheProductRoutesCreateAndRead(t *testing.T) {
	s := newServer(t)
	made := s.owner(t, "POST", "/products", `{"name":"Payments","importance":"critical"}`)
	if made.status != 201 || made.etag == "" || field(made.body, "slug") != "payments" || field(made.body, "owner") != "" {
		t.Fatalf("create: %d %v", made.status, made.body)
	}
	if got := s.owner(t, "POST", "/products", `{"name":"Payments again","slug":"payments"}`); got.status != 409 {
		t.Errorf("a second payments: %d %v", got.status, got.body)
	}
	if got := s.owner(t, "POST", "/products", `{"name":"x","importance":"vital"}`); got.status != 400 && got.status != 422 {
		t.Errorf("an importance outside the list: %d", got.status)
	}
	if got := s.owner(t, "GET", "/products/missing", ""); got.status != 404 {
		t.Errorf("a Product that is not there: %d", got.status)
	}
	if page := s.owner(t, "GET", "/products?state=active", ""); page.status != 200 || len(items(page.body)) != 1 {
		t.Errorf("the list: %d %v", page.status, page.body)
	}
}

// A change needs If-Match and refuses a stale one; a Product is archived and comes back with the version it was read at.
func TestTheProductRoutesChangeAtTheVersionRead(t *testing.T) {
	s := newServer(t)
	made := s.owner(t, "POST", "/products", `{"name":"Payments"}`)
	if got := s.owner(t, "PATCH", "/products/payments", `{"importance":"high"}`); got.status != 428 {
		t.Errorf("a change with no If-Match: %d", got.status)
	}
	if got := s.owner(t, "PATCH", "/products/payments", `{"importance":"high"}`, "If-Match", `"stale"`); got.status != 412 {
		t.Errorf("a change with a stale If-Match: %d", got.status)
	}
	changed := s.owner(t, "PATCH", "/products/payments", `{"importance":"high"}`, "If-Match", made.etag)
	if changed.status != 200 || field(changed.body, "importance") != "high" || changed.etag == made.etag {
		t.Errorf("change: %d %v", changed.status, changed.body)
	}
	archived := s.owner(t, "POST", "/products/payments/archive", `{}`, "If-Match", changed.etag)
	if archived.status != 200 || !isTrue(archived.body["archived"]) {
		t.Fatalf("archive: %d %v", archived.status, archived.body)
	}
	back := s.owner(t, "POST", "/products/payments/unarchive", `{}`, "If-Match", archived.etag)
	if back.status != 200 || isTrue(back.body["archived"]) {
		t.Errorf("unarchive: %d %v", back.status, back.body)
	}
}

// Each permission is held to its operations: a reader reads and stars and changes nothing else; a service reads and writes but does
// not star, because a star is a person's.
func TestEachPermissionOfTheModuleIsHeldToItsOperations(t *testing.T) {
	s := newServer(t)
	p := s.w.project(t, s.acme, uuid.Nil, "checkout")
	s.owner(t, "POST", "/products", `{"name":"Payments"}`)
	for _, c := range []struct {
		name, token, method, path, body string
		want                            int
	}{
		{"a reader lists Products", "reader", "GET", "/products", "", 200},
		{"a reader lists Projects", "reader", "GET", "/projects", "", 200},
		{"a reader reads a Project", "reader", "GET", "/projects/" + p.ID.String(), "", 200},
		{"a reader makes a Product", "reader", "POST", "/products", `{"name":"Mine"}`, 404},
		{"a reader describes a Project", "reader", "PATCH", "/projects/" + p.ID.String(), `{"description":"x"}`, 404},
		{"a reader archives a Product", "reader", "POST", "/products/payments/archive", `{}`, 404},
		{"a reader stars", "reader", "PUT", "/projects/" + p.ID.String() + "/star", "", 200},
		{"a service stars", "service", "PUT", "/projects/" + p.ID.String() + "/star", "", 403},
		{"a service lists mine", "service", "GET", "/projects?mine=true", "", 403},
		{"a service lists", "service", "GET", "/projects", "", 200},
	} {
		if got := s.call(t, c.token, "acme", c.method, c.path, c.body, "If-Match", `"x"`); got.status != c.want {
			t.Errorf("%s: %d %v, want %d", c.name, got.status, got.body, c.want)
		}
	}
}

// The list follows its cursor and reads a Project with an ETag; a Project nobody described has no Product and the source none.
func TestTheProjectRoutesListAndRead(t *testing.T) {
	s := newServer(t)
	for _, name := range []string{"charlie", "alpha", "bravo"} {
		s.w.project(t, s.acme, uuid.Nil, name)
	}
	first := s.owner(t, "GET", "/projects?limit=2", "")
	if first.status != 200 || len(items(first.body)) != 2 || field(first.body, "next_cursor") == "" {
		t.Fatalf("the first page: %d %v", first.status, first.body)
	}
	second := s.owner(t, "GET", "/projects?limit=2&cursor="+field(first.body, "next_cursor"), "")
	if second.status != 200 || len(items(second.body)) != 2 {
		t.Errorf("the second page: %d %v", second.status, second.body)
	}
	got := s.owner(t, "GET", "/projects/"+s.firstID(t, first), "")
	if got.status != 200 || got.etag == "" || got.body["product"] != nil || field(got.body, "source") != "none" {
		t.Errorf("read: %d %v", got.status, got.body)
	}
	if bad := s.owner(t, "GET", "/projects?state=gone", ""); bad.status != 400 && bad.status != 422 {
		t.Errorf("a state outside the list: %d", bad.status)
	}
	if missing := s.owner(t, "GET", "/projects/"+uuid.NewString(), ""); missing.status != 404 {
		t.Errorf("a Project that is not there: %d", missing.status)
	}
}

// firstID is the id of the first item of a page.
func (*server) firstID(t *testing.T, page answer) string {
	t.Helper()
	one, ok := items(page.body)[0].(map[string]any)
	if !ok {
		t.Fatalf("an item: %v", items(page.body)[0])
	}
	return field(one, "id")
}

// The facts of a Project change at the version read: the first description leaves the owner empty, a stale version is refused.
func TestTheProjectRoutesDescribeAtTheVersionRead(t *testing.T) {
	s := newServer(t)
	id := s.w.project(t, s.acme, uuid.Nil, "alpha").ID.String()
	got := s.owner(t, "GET", "/projects/"+id, "")
	if bad := s.owner(t, "PATCH", "/projects/"+id, `{"description":"x"}`); bad.status != 428 {
		t.Errorf("a change with no If-Match: %d", bad.status)
	}
	done := s.owner(t, "PATCH", "/projects/"+id, `{"description":"x","tags":["web"]}`, "If-Match", got.etag)
	if done.status != 200 || field(done.body, "owner") != "" || done.etag == got.etag {
		t.Errorf("describe: %d %v", done.status, done.body)
	}
	if other := s.owner(t, "PATCH", "/projects/"+id, `{"owner":"`+uuid.NewString()+`"}`, "If-Match", done.etag); other.status != 422 {
		t.Errorf("another person named owner: %d %v", other.status, other.body)
	}
	if stale := s.owner(t, "PATCH", "/projects/"+id, `{"description":"y"}`, "If-Match", got.etag); stale.status != 412 {
		t.Errorf("a stale change: %d", stale.status)
	}
	if bad := s.owner(t, "PATCH", "/projects/"+id, `{"importance":"vital"}`, "If-Match", done.etag); bad.status != 400 && bad.status != 422 {
		t.Errorf("an importance outside the list: %d", bad.status)
	}
}

// A Project is starred and unstarred, and the starred list holds it.
func TestTheProjectRoutesStar(t *testing.T) {
	s := newServer(t)
	id := s.w.project(t, s.acme, uuid.Nil, "alpha").ID.String()
	s.owner(t, "PATCH", "/projects/"+id, `{"tags":["web"]}`, "If-Match", s.owner(t, "GET", "/projects/"+id, "").etag)
	starred := s.owner(t, "PUT", "/projects/"+id+"/star", "")
	if starred.status != 200 || !isTrue(starred.body["starred"]) {
		t.Errorf("star: %d %v", starred.status, starred.body)
	}
	if list := s.owner(t, "GET", "/projects?starred=true&tag=web", ""); list.status != 200 || len(items(list.body)) != 1 {
		t.Errorf("the starred list: %d %v", list.status, list.body)
	}
	if off := s.owner(t, "DELETE", "/projects/"+id+"/star", ""); off.status != 200 || isTrue(off.body["starred"]) {
		t.Errorf("unstar: %d %v", off.status, off.body)
	}
}

// Across the wall: a caller of one Organization asking for the Projects, Products and facts of another gets nothing of it.
func TestARouteOfOneOrganizationShowsNothingOfAnother(t *testing.T) {
	s := newServer(t)
	theirs := s.w.project(t, s.w.b, uuid.Nil, "secret-project")
	s.call(t, "owner", "other", "POST", "/products", `{"name":"Secret"}`)
	if got := s.owner(t, "GET", "/projects/"+theirs.ID.String(), ""); got.status != 404 {
		t.Errorf("a Project of another Organization: %d", got.status)
	}
	if got := s.owner(t, "GET", "/products/secret", ""); got.status != 404 {
		t.Errorf("a Product of another Organization: %d", got.status)
	}
	list := s.owner(t, "GET", "/projects", "")
	if strings.Contains(string(mustJSON(t, list.body)), "secret-project") {
		t.Errorf("the list shows another Organization's Project: %v", list.body)
	}
	if got := s.owner(t, "PUT", "/projects/"+theirs.ID.String()+"/star", ""); got.status != 404 {
		t.Errorf("a star across the wall: %d", got.status)
	}
}

func isTrue(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
