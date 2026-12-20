package delivery_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

// The callers: the owner holds every permission of the contract, the maintainer all but delivery.protect, and the viewer only delivery.read.
var (
	maintainer = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
	viewer     = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
)

type callers struct{}

func (callers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	id := person
	switch token {
	case "maintainer":
		id = maintainer
	case "viewer":
		id = viewer
	}
	return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
}

type roles struct{ byCaller map[uuid.UUID][]string }

func (h roles) Authorize(_ context.Context, req api.AuthzRequest) error {
	if slices.Contains(h.byCaller[req.Principal.ID], req.Permission) {
		return nil
	}
	return api.ErrDenied
}

var contractRoles = roles{byCaller: map[uuid.UUID][]string{
	person:     {"delivery.read", "delivery.create", "delivery.admin", "delivery.protect"},
	maintainer: {"delivery.read", "delivery.create", "delivery.admin"},
	viewer:     {"delivery.read"},
}}

type server struct{ ts *httptest.Server }

func newServer(t *testing.T) *server {
	t.Helper()
	started := moduletest.Start(t, delivery.Module{})
	man := delivery.Module{}.Manifest()
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, started.Set.Participants(clock.NewFake(time.Now()))...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), started.Set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: callers{},
		Authorizer: contractRoles, Clock: clock.NewFake(time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC)),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &server{ts: ts}
}

type answer struct {
	status   int
	etag     string
	location string
	body     map[string]any
}

func (s *server) call(t *testing.T, method, path, body string, header ...string) answer {
	t.Helper()
	return s.callAs(t, "owner", method, path, body, header...)
}

func (s *server) callAs(t *testing.T, token, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/acme/delivery"+path, rd)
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
	out := answer{status: res.StatusCode, etag: res.Header.Get("ETag"), location: res.Header.Get("Location"), body: map[string]any{}}
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) > 0 && json.Unmarshal(raw, &out.body) != nil {
		out.body = map[string]any{"raw": string(raw)}
	}
	return out
}

func text(body map[string]any, key string) string {
	v, ok := body[key].(string)
	if !ok {
		return ""
	}
	return v
}

func listed(body map[string]any) []any {
	v, ok := body["items"].([]any)
	if !ok {
		return nil
	}
	return v
}

func nested(body map[string]any, key string) map[string]any {
	v, ok := body[key].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return v
}

// The routes answer with the status and the ETag the contract names: a creation is 201 with its location, a read carries the version,
// a change needs If-Match and refuses a stale one, and a second environment of the same name in any case is a conflict.
func TestTheEnvironmentRoutesAnswerAsTheContractNames(t *testing.T) {
	s := newServer(t)
	if got := s.call(t, "GET", "/environments", ""); got.status != 200 || len(listed(got.body)) != 0 {
		t.Fatalf("an Organization with none: %d %v", got.status, got.body)
	}
	created := s.call(t, "POST", "/environments", `{"name":"production","window":{"days":["mon","tue"],"from":"09:00","to":"16:00","zone":"Europe/Berlin"}}`)
	eff := nested(created.body, "effective")
	if created.status != 201 || created.etag == "" || !strings.HasSuffix(created.location, "/delivery/environments/production") ||
		created.body["tier"] != "production" || eff["production_like"] != true || eff["change"] != "required" || eff["protected"] != true {
		t.Fatalf("create: %d %v %q", created.status, created.body, created.location)
	}
	if got := s.call(t, "POST", "/environments", `{"name":"PRODUCTION"}`); got.status != 409 {
		t.Errorf("a second production: %d %v", got.status, got.body)
	}
	if got := s.call(t, "POST", "/environments", `{"name":"ensure"}`); got.status != 422 {
		t.Errorf("a reserved name: %d", got.status)
	}
	if got := s.call(t, "POST", "/environments", `{"name":"x","extra":1}`); got.status != 400 {
		t.Errorf("a field the contract lacks: %d", got.status)
	}
	read := s.call(t, "GET", "/environments/Production", "")
	if read.status != 200 || read.etag != created.etag {
		t.Errorf("read: %d etag %q", read.status, read.etag)
	}
	if got := s.call(t, "GET", "/environments/nope", ""); got.status != 404 {
		t.Errorf("an unknown environment: %d", got.status)
	}
	body := `{"description":"live traffic"}`
	if got := s.call(t, "PATCH", "/environments/production", body); got.status != 428 {
		t.Errorf("a change with no If-Match: %d", got.status)
	}
	if got := s.call(t, "PATCH", "/environments/production", body, "If-Match", `"stale"`); got.status != 412 {
		t.Errorf("a change with a stale If-Match: %d", got.status)
	}
	changed := s.call(t, "PATCH", "/environments/production", body, "If-Match", created.etag)
	if changed.status != 200 || changed.body["description"] != "live traffic" || changed.etag == created.etag {
		t.Errorf("change: %d %v", changed.status, changed.body)
	}
}

func TestEnsureFindsOrMakesAndNeedsThePermissionToMake(t *testing.T) {
	s := newServer(t)
	made := s.call(t, "POST", "/environments/ensure", `{"name":"qa-1"}`)
	if made.status != 201 || made.body["tier"] != "test" || made.location == "" {
		t.Fatalf("ensure that makes: %d %v", made.status, made.body)
	}
	found := s.call(t, "POST", "/environments/ensure", `{"name":"QA-1","tier":"production"}`)
	if found.status != 200 || found.body["id"] != made.body["id"] || found.body["tier"] != "test" {
		t.Errorf("ensure that finds: %d %v", found.status, found.body)
	}
	if got := s.callAs(t, "viewer", "POST", "/environments/ensure", `{"name":"qa-2"}`); got.status != 404 {
		t.Errorf("ensure by a viewer: %d", got.status)
	}
	if got := s.callAs(t, "viewer", "GET", "/environments/qa-2", ""); got.status != 404 {
		t.Errorf("the refused ensure made nothing: %d", got.status)
	}
	if got := s.callAs(t, "viewer", "GET", "/environments/qa-1", ""); got.status != 200 {
		t.Errorf("a viewer reads: %d", got.status)
	}
}

func TestProtectionNeedsTheOwnerAndMovesTheEffectiveSettings(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "/environments", `{"name":"prod"}`)
	body := `{"change":"record","protection":"open","min_approvals":2,"self_approval":"deny","window":{"days":["sat"],"outside":"refuse"}}`
	if got := s.callAs(t, "maintainer", "PUT", "/environments/prod/protection", body, "If-Match", created.etag); got.status != 404 {
		t.Errorf("a maintainer changes protection, which is refused as not found: %d", got.status)
	}
	if got := s.call(t, "PUT", "/environments/prod/protection", body); got.status != 428 {
		t.Errorf("no If-Match: %d", got.status)
	}
	if got := s.call(t, "PUT", "/environments/prod/protection", `{"window":{"days":["sat"]},"remove_window":true}`, "If-Match", created.etag); got.status != 422 {
		t.Errorf("a window and its removal: %d", got.status)
	}
	if got := s.call(t, "PUT", "/environments/prod/protection", `{"tier":"uat"}`, "If-Match", created.etag); got.status != 422 {
		t.Errorf("a tier that is not defined: %d", got.status)
	}
	set := s.call(t, "PUT", "/environments/prod/protection", body, "If-Match", created.etag)
	eff := nested(set.body, "effective")
	if set.status != 200 || set.body["change"] != "record" || set.body["protection"] != "open" || eff["change"] != "record" || eff["protected"] != false ||
		eff["change_inherited"] != false || set.body["min_approvals"] != float64(2) || nested(set.body, "window")["outside"] != "refuse" {
		t.Fatalf("protect: %d %v", set.status, set.body)
	}
	cleared := s.call(t, "PUT", "/environments/prod/protection", `{"remove_window":true,"change":"tier","protection":"tier"}`, "If-Match", set.etag)
	eff = nested(cleared.body, "effective")
	if cleared.status != 200 || cleared.body["window"] != nil || eff["change"] != "required" || eff["protected"] != true {
		t.Errorf("remove the window and follow the tier: %d %v", cleared.status, cleared.body)
	}
}

func TestArchiveOrderRemoveAndCheckRoutes(t *testing.T) {
	s := newServer(t)
	for _, n := range []string{"dev", "stg", "prod"} {
		s.call(t, "POST", "/environments", `{"name":"`+n+`"}`)
	}
	ordered := s.call(t, "POST", "/environments/order", `{"names":["prod","dev","stg"]}`)
	if ordered.status != 200 || len(ordered.body["names"].([]any)) != 3 {
		t.Fatalf("order: %d %v", ordered.status, ordered.body)
	}
	if got := s.call(t, "POST", "/environments/order", `{"names":["prod","dev"]}`); got.status != 422 {
		t.Errorf("an order that leaves one out: %d", got.status)
	}
	page := s.call(t, "GET", "/environments?limit=2", "")
	if page.status != 200 || len(listed(page.body)) != 2 || text(page.body, "next_cursor") == "" || text(listed(page.body)[0].(map[string]any), "name") != "prod" {
		t.Fatalf("the first page: %d %v", page.status, page.body)
	}
	rest := s.call(t, "GET", "/environments?limit=2&cursor="+text(page.body, "next_cursor"), "")
	if rest.status != 200 || len(listed(rest.body)) != 1 || text(listed(rest.body)[0].(map[string]any), "name") != "stg" {
		t.Errorf("the second page: %d %v", rest.status, rest.body)
	}
	dev := s.call(t, "GET", "/environments/dev", "")
	if got := s.call(t, "POST", "/environments/dev/remove", `{"confirm":"dev"}`, "If-Match", dev.etag); got.status != 409 {
		t.Errorf("remove before archive: %d", got.status)
	}
	archived := s.call(t, "POST", "/environments/dev/archive", "{}", "If-Match", dev.etag)
	if archived.status != 200 || archived.body["archived"] != true {
		t.Fatalf("archive: %d %v", archived.status, archived.body)
	}
	check := s.call(t, "GET", "/environments/dev/admission", "")
	if check.status != 200 || check.body["state"] != "refused" || check.body["reason"] != "archived" {
		t.Errorf("an archived environment: %d %v", check.status, check.body)
	}
	if got := s.call(t, "POST", "/environments/dev/remove", `{"confirm":"nope"}`, "If-Match", archived.etag); got.status != 422 {
		t.Errorf("remove with the wrong name: %d", got.status)
	}
	if got := s.callAs(t, "maintainer", "POST", "/environments/dev/remove", `{"confirm":"dev"}`, "If-Match", archived.etag); got.status != 404 {
		t.Errorf("a maintainer removes: %d", got.status)
	}
	unarchived := s.call(t, "POST", "/environments/dev/unarchive", "{}", "If-Match", archived.etag)
	if unarchived.status != 200 || unarchived.body["archived"] != false {
		t.Errorf("unarchive: %d %v", unarchived.status, unarchived.body)
	}
	again := s.call(t, "POST", "/environments/dev/archive", "{}", "If-Match", unarchived.etag)
	if got := s.call(t, "POST", "/environments/dev/remove", `{"confirm":"dev"}`, "If-Match", again.etag); got.status != 204 {
		t.Errorf("remove: %d", got.status)
	}
	if got := s.call(t, "GET", "/environments/dev", ""); got.status != 404 {
		t.Errorf("after the removal: %d", got.status)
	}
}

func TestTierRoutes(t *testing.T) {
	s := newServer(t)
	empty := s.call(t, "GET", "/tiers", "")
	built, _ := empty.body["built_in"].([]any)
	if empty.status != 200 || len(listed(empty.body)) != 0 || len(built) != 4 {
		t.Fatalf("no tiers defined: %d %v", empty.status, empty.body)
	}
	created := s.call(t, "POST", "/tiers", `{"key":"uat","label":"User acceptance","production_like":false}`)
	if created.status != 201 || created.etag == "" || created.body["built_in"] != false {
		t.Fatalf("create: %d %v", created.status, created.body)
	}
	if got := s.call(t, "POST", "/tiers", `{"key":"uat","label":"again","production_like":true}`); got.status != 409 {
		t.Errorf("the same key: %d", got.status)
	}
	s.call(t, "POST", "/tiers", `{"key":"production","label":"Prod","production_like":true}`)
	listing := s.call(t, "GET", "/tiers", "")
	built, _ = listing.body["built_in"].([]any)
	if len(listed(listing.body)) != 2 || len(built) != 3 {
		t.Errorf("the replaced built-in tier is not listed twice: %d %v", len(listed(listing.body)), listing.body)
	}
	if got := s.call(t, "PATCH", "/tiers/uat", `{"label":"UAT"}`); got.status != 428 {
		t.Errorf("a change with no If-Match: %d", got.status)
	}
	if got := s.callAs(t, "maintainer", "PATCH", "/tiers/uat", `{"label":"UAT"}`, "If-Match", created.etag); got.status != 404 {
		t.Errorf("a maintainer changes a tier: %d", got.status)
	}
	changed := s.call(t, "PATCH", "/tiers/uat", `{"label":"UAT","production_like":true}`, "If-Match", created.etag)
	if changed.status != 200 || changed.body["label"] != "UAT" || changed.body["production_like"] != true {
		t.Errorf("change: %d %v", changed.status, changed.body)
	}
	s.call(t, "POST", "/environments", `{"name":"uat-1","tier":"uat"}`)
	if got := s.call(t, "DELETE", "/tiers/uat", "", "If-Match", changed.etag); got.status != 409 {
		t.Errorf("a tier in use: %d", got.status)
	}
	if got := s.call(t, "DELETE", "/tiers/nope", "", "If-Match", changed.etag); got.status != 404 {
		t.Errorf("an unknown tier: %d", got.status)
	}
	other := s.call(t, "POST", "/tiers", `{"key":"scratch","label":"Scratch","production_like":false}`)
	if got := s.call(t, "DELETE", "/tiers/scratch", "", "If-Match", other.etag); got.status != 204 {
		t.Errorf("remove: %d", got.status)
	}
}

func TestFreezeRoutesAndTheCheckThatReadsThem(t *testing.T) {
	s := newServer(t)
	s.call(t, "POST", "/environments", `{"name":"prod"}`)
	body := `{"environment":"prod","reason":"Year-end freeze","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-09T00:00:00Z"}`
	created := s.call(t, "POST", "/freezes", body)
	if created.status != 201 || created.body["state"] != "active" || created.body["environment"] != "prod" {
		t.Fatalf("create: %d %v", created.status, created.body)
	}
	if got := s.callAs(t, "viewer", "POST", "/freezes", body); got.status != 404 {
		t.Errorf("a viewer sets a freeze: %d", got.status)
	}
	if got := s.call(t, "POST", "/freezes", `{"reason":"x","starts_at":"2026-01-09T00:00:00Z","ends_at":"2026-01-01T00:00:00Z"}`); got.status != 422 {
		t.Errorf("ends before it starts: %d", got.status)
	}
	if got := s.call(t, "POST", "/freezes", `{"environment":"nope","reason":"x","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-09T00:00:00Z"}`); got.status != 404 {
		t.Errorf("an environment that is not there: %d", got.status)
	}
	check := s.call(t, "GET", "/environments/prod/admission", "")
	frozen := nested(check.body, "freeze")
	if check.status != 200 || check.body["state"] != "refused" || check.body["reason"] != "frozen" || frozen["reason"] != "Year-end freeze" {
		t.Errorf("check in the freeze: %d %v", check.status, check.body)
	}
	if got := s.call(t, "GET", "/environments/prod/admission?purpose=rollback", ""); got.body["state"] != "open" || got.body["exempt"] != true {
		t.Errorf("check for a rollback: %d %v", got.status, got.body)
	}
	if got := s.call(t, "GET", "/environments/prod/admission?at=2026-02-01T00:00:00Z", ""); got.body["state"] != "open" {
		t.Errorf("check after the freeze: %v", got.body)
	}
	if got := s.call(t, "GET", "/environments/prod/admission?at=yesterday", ""); got.status != 400 && got.status != 422 {
		t.Errorf("check at a time that is not one: %d", got.status)
	}
	listing := s.call(t, "GET", "/freezes?environment=prod&state=current", "")
	if listing.status != 200 || len(listed(listing.body)) != 1 {
		t.Errorf("list: %d %v", listing.status, listing.body)
	}
	id := text(created.body, "id")
	if got := s.callAs(t, "maintainer", "POST", "/freezes/"+id+"/lift", "{}"); got.status != 404 {
		t.Errorf("a maintainer lifts a freeze: %d", got.status)
	}
	lifted := s.call(t, "POST", "/freezes/"+id+"/lift", "{}")
	if lifted.status != 200 || lifted.body["state"] != "lifted" {
		t.Errorf("lift: %d %v", lifted.status, lifted.body)
	}
	if got := s.call(t, "POST", "/freezes/"+id+"/lift", "{}"); got.status != 409 {
		t.Errorf("lift twice: %d", got.status)
	}
	if got := s.call(t, "POST", "/freezes/"+uuid.NewString()+"/lift", "{}"); got.status != 404 {
		t.Errorf("lift an unknown freeze: %d", got.status)
	}
	if got := s.call(t, "GET", "/environments/prod/admission", ""); got.body["state"] != "open" {
		t.Errorf("check after the lift: %v", got.body)
	}
}
