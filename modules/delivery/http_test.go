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
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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

func (h roles) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return h.Authorize(ctx, req)
}

var contractRoles = roles{byCaller: map[uuid.UUID][]string{
	person:     {"delivery.read", "delivery.create", "delivery.admin", "delivery.protect"},
	maintainer: {"delivery.read", "delivery.create", "delivery.admin"},
	viewer:     {"delivery.read"},
}}

type server struct{ ts *httptest.Server }

func newServer(t *testing.T) *server {
	t.Helper()
	set, err := module.Load(delivery.Module{})
	if err != nil {
		t.Fatal(err)
	}
	man := delivery.Module{}.Manifest()
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(time.Now()))...)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	deps := moduletest.Deps()
	deps.Authorizer, deps.Organizations = contractRoles, api.CellOrganizations(cell) // the module asks what the door would answer
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	rec := recordtest.Memory()
	if err = errors.Join(api.DeclareKinds(rec.Registry()), set.DeclareKinds(rec.Registry())); err != nil {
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

// builtIn is the built-in tiers of a page of tiers.
func builtIn(body map[string]any) []any {
	v, ok := body["built_in"].([]any)
	if !ok {
		return nil
	}
	return v
}

// item is the i-th item of a page, as an object.
func item(body map[string]any, i int) map[string]any {
	all := listed(body)
	if i >= len(all) {
		return map[string]any{}
	}
	v, ok := all[i].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return v
}

// is says whether the field of the body holds the value.
func is(body map[string]any, key string, want any) bool { return body[key] == want }

func (s *server) status(t *testing.T, want int, what, method, path, body string, header ...string) answer {
	t.Helper()
	got := s.call(t, method, path, body, header...)
	if got.status != want {
		t.Errorf("%s: %d %v, want %d", what, got.status, got.body, want)
	}
	return got
}

func (s *server) statusAs(t *testing.T, token string, want int, what, method, path, body string, header ...string) answer {
	t.Helper()
	got := s.callAs(t, token, method, path, body, header...)
	if got.status != want {
		t.Errorf("%s: %d %v, want %d", what, got.status, got.body, want)
	}
	return got
}

const windowBody = `{"name":"production","window":{"days":["mon","tue"],"from":"09:00","to":"16:00","zone":"Europe/Berlin"}}`

// The routes answer with the status and the ETag the contract names: a creation is 201 with its location and the effective settings of
// its tier, a read carries the version, and a second environment of the same name in any case is a conflict.
func TestTheCreateAndReadRoutesAnswerAsTheContractNames(t *testing.T) {
	s := newServer(t)
	if got := s.status(t, 200, "an Organization with none", "GET", "/environments", ""); len(listed(got.body)) != 0 {
		t.Fatalf("an Organization with none lists %v", got.body)
	}
	created := s.status(t, 201, "create", "POST", "/environments", windowBody)
	eff := nested(created.body, "effective")
	if created.etag == "" || !strings.HasSuffix(created.location, "/delivery/environments/production") || !is(created.body, "tier", "production") {
		t.Errorf("create: %v %q", created.body, created.location)
	}
	if !is(eff, "production_like", true) || !is(eff, "change", "record") || !is(eff, "protected", true) {
		t.Errorf("effective settings of production: %v", eff)
	}
	s.status(t, 409, "a second production in another case", "POST", "/environments", `{"name":"PRODUCTION"}`)
	s.status(t, 422, "a reserved name", "POST", "/environments", `{"name":"ensure"}`)
	s.status(t, 400, "a field the contract lacks", "POST", "/environments", `{"name":"x","extra":1}`)
	read := s.status(t, 200, "read", "GET", "/environments/Production", "")
	if read.etag != created.etag {
		t.Errorf("etag %q, want %q", read.etag, created.etag)
	}
	s.status(t, 404, "an unknown environment", "GET", "/environments/nope", "")
}

func TestAChangeNeedsTheVersionItWasMadeAgainst(t *testing.T) {
	s := newServer(t)
	created := s.status(t, 201, "create", "POST", "/environments", `{"name":"production"}`)
	body := `{"description":"live traffic"}`
	s.status(t, 428, "a change with no If-Match", "PATCH", "/environments/production", body)
	s.status(t, 412, "a change with a stale If-Match", "PATCH", "/environments/production", body, "If-Match", `"stale"`)
	changed := s.status(t, 200, "change", "PATCH", "/environments/production", body, "If-Match", created.etag)
	if !is(changed.body, "description", "live traffic") || changed.etag == created.etag {
		t.Errorf("change: %v", changed.body)
	}
}

func TestEnsureFindsOrMakesAndNeedsThePermissionToMake(t *testing.T) {
	s := newServer(t)
	made := s.status(t, 201, "ensure that makes", "POST", "/environments/ensure", `{"name":"qa-1"}`)
	if !is(made.body, "tier", "test") || made.location == "" {
		t.Errorf("ensure that makes: %v", made.body)
	}
	found := s.status(t, 200, "ensure that finds", "POST", "/environments/ensure", `{"name":"QA-1","tier":"production"}`)
	if found.body["id"] != made.body["id"] || !is(found.body, "tier", "test") {
		t.Errorf("ensure that finds: %v", found.body)
	}
	s.statusAs(t, "viewer", 404, "ensure by a viewer", "POST", "/environments/ensure", `{"name":"qa-2"}`)
	s.statusAs(t, "viewer", 404, "the refused ensure made nothing", "GET", "/environments/qa-2", "")
	s.statusAs(t, "viewer", 200, "a viewer reads", "GET", "/environments/qa-1", "")
}

func TestProtectionNeedsTheOwnerAndMovesTheEffectiveSettings(t *testing.T) {
	s := newServer(t)
	created := s.status(t, 201, "create", "POST", "/environments", `{"name":"prod"}`)
	body := `{"change":"record","protection":"open","min_approvals":2,"self_approval":"deny","window":{"days":["sat"],"outside":"refuse"}}`
	s.statusAs(t, "maintainer", 404, "a maintainer changes protection", "PUT", "/environments/prod/protection", body, "If-Match", created.etag)
	s.status(t, 428, "no If-Match", "PUT", "/environments/prod/protection", body)
	s.status(t, 422, "a window and its removal", "PUT", "/environments/prod/protection", `{"window":{"days":["sat"]},"remove_window":true}`, "If-Match", created.etag)
	s.status(t, 422, "a tier that is not defined", "PUT", "/environments/prod/protection", `{"tier":"uat"}`, "If-Match", created.etag)
	set := s.status(t, 200, "protect", "PUT", "/environments/prod/protection", body, "If-Match", created.etag)
	eff := nested(set.body, "effective")
	if !is(set.body, "change", "record") || !is(set.body, "protection", "open") || !is(set.body, "min_approvals", float64(2)) || !is(nested(set.body, "window"), "outside", "refuse") {
		t.Errorf("protect: %v", set.body)
	}
	if !is(eff, "change", "record") || !is(eff, "protected", false) || !is(eff, "change_inherited", false) {
		t.Errorf("effective after protect: %v", eff)
	}
	cleared := s.status(t, 200, "remove the window and follow the tier", "PUT", "/environments/prod/protection", `{"remove_window":true,"change":"tier","protection":"tier"}`, "If-Match", set.etag)
	eff = nested(cleared.body, "effective")
	if cleared.body["window"] != nil || !is(eff, "change", "record") || !is(eff, "protected", true) {
		t.Errorf("after following the tier: %v", cleared.body)
	}
}

func TestTheOrderAndThePagesOfTheList(t *testing.T) {
	s := newServer(t)
	for _, n := range []string{"dev", "stg", "prod"} {
		s.status(t, 201, "create "+n, "POST", "/environments", `{"name":"`+n+`"}`)
	}
	ordered := s.status(t, 200, "order", "POST", "/environments/order", `{"names":["prod","dev","stg"]}`)
	if names, ok := ordered.body["names"].([]any); !ok || len(names) != 3 {
		t.Errorf("order: %v", ordered.body)
	}
	s.status(t, 422, "an order that leaves one out", "POST", "/environments/order", `{"names":["prod","dev"]}`)
	page := s.status(t, 200, "the first page", "GET", "/environments?limit=2", "")
	if len(listed(page.body)) != 2 || text(page.body, "next_cursor") == "" || !is(item(page.body, 0), "name", "prod") {
		t.Fatalf("the first page: %v", page.body)
	}
	rest := s.status(t, 200, "the second page", "GET", "/environments?limit=2&cursor="+text(page.body, "next_cursor"), "")
	if len(listed(rest.body)) != 1 || !is(item(rest.body, 0), "name", "stg") {
		t.Errorf("the second page: %v", rest.body)
	}
}

func TestArchiveAndRemoveRoutes(t *testing.T) {
	s := newServer(t)
	dev := s.status(t, 201, "create", "POST", "/environments", `{"name":"dev"}`)
	s.status(t, 409, "remove before archive", "POST", "/environments/dev/remove", `{"confirm":"dev"}`, "If-Match", dev.etag)
	archived := s.status(t, 200, "archive", "POST", "/environments/dev/archive", "{}", "If-Match", dev.etag)
	if !is(archived.body, "archived", true) {
		t.Fatalf("archive: %v", archived.body)
	}
	check := s.status(t, 200, "an archived environment", "GET", "/environments/dev/admission", "")
	if !is(check.body, "state", "refused") || !is(check.body, "reason", "archived") {
		t.Errorf("an archived environment: %v", check.body)
	}
	s.status(t, 422, "remove with the wrong name", "POST", "/environments/dev/remove", `{"confirm":"nope"}`, "If-Match", archived.etag)
	s.statusAs(t, "maintainer", 404, "a maintainer removes", "POST", "/environments/dev/remove", `{"confirm":"dev"}`, "If-Match", archived.etag)
	unarchived := s.status(t, 200, "unarchive", "POST", "/environments/dev/unarchive", "{}", "If-Match", archived.etag)
	if !is(unarchived.body, "archived", false) {
		t.Errorf("unarchive: %v", unarchived.body)
	}
	again := s.status(t, 200, "archive again", "POST", "/environments/dev/archive", "{}", "If-Match", unarchived.etag)
	s.status(t, 204, "remove", "POST", "/environments/dev/remove", `{"confirm":"dev"}`, "If-Match", again.etag)
	s.status(t, 404, "after the removal", "GET", "/environments/dev", "")
}

func TestTierRoutesDefineAndChange(t *testing.T) {
	s := newServer(t)
	empty := s.status(t, 200, "no tiers defined", "GET", "/tiers", "")
	if len(listed(empty.body)) != 0 || len(builtIn(empty.body)) != 4 {
		t.Fatalf("no tiers defined: %v", empty.body)
	}
	created := s.status(t, 201, "create", "POST", "/tiers", `{"key":"uat","label":"User acceptance","production_like":false}`)
	if created.etag == "" || !is(created.body, "built_in", false) {
		t.Fatalf("create: %v", created.body)
	}
	s.status(t, 409, "the same key", "POST", "/tiers", `{"key":"uat","label":"again","production_like":true}`)
	s.status(t, 201, "replace a built-in tier", "POST", "/tiers", `{"key":"production","label":"Prod","production_like":true}`)
	listing := s.status(t, 200, "list", "GET", "/tiers", "")
	if len(listed(listing.body)) != 2 || len(builtIn(listing.body)) != 3 {
		t.Errorf("a replaced built-in tier is not listed twice: %d %v", len(listed(listing.body)), listing.body)
	}
	s.status(t, 428, "a change with no If-Match", "PATCH", "/tiers/uat", `{"label":"UAT"}`)
	s.statusAs(t, "maintainer", 404, "a maintainer changes a tier", "PATCH", "/tiers/uat", `{"label":"UAT"}`, "If-Match", created.etag)
	changed := s.status(t, 200, "change", "PATCH", "/tiers/uat", `{"label":"UAT","production_like":true}`, "If-Match", created.etag)
	if !is(changed.body, "label", "UAT") || !is(changed.body, "production_like", true) {
		t.Errorf("change: %v", changed.body)
	}
}

func TestTierRoutesRemove(t *testing.T) {
	s := newServer(t)
	used := s.status(t, 201, "create", "POST", "/tiers", `{"key":"uat","label":"UAT","production_like":false}`)
	s.status(t, 201, "an environment in it", "POST", "/environments", `{"name":"uat-1","tier":"uat"}`)
	s.status(t, 409, "a tier in use", "DELETE", "/tiers/uat", "", "If-Match", used.etag)
	s.status(t, 404, "an unknown tier", "DELETE", "/tiers/nope", "", "If-Match", used.etag)
	other := s.status(t, 201, "create another", "POST", "/tiers", `{"key":"scratch","label":"Scratch","production_like":false}`)
	s.status(t, 204, "remove", "DELETE", "/tiers/scratch", "", "If-Match", other.etag)
}

const yearEnd = `{"environment":"prod","reason":"Year-end freeze","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-09T00:00:00Z"}`

func TestFreezeRoutesSetAndList(t *testing.T) {
	s := newServer(t)
	s.status(t, 201, "create prod", "POST", "/environments", `{"name":"prod"}`)
	created := s.status(t, 201, "set a freeze", "POST", "/freezes", yearEnd)
	if !is(created.body, "state", "active") || !is(created.body, "environment", "prod") {
		t.Fatalf("create: %v", created.body)
	}
	s.statusAs(t, "viewer", 404, "a viewer sets a freeze", "POST", "/freezes", yearEnd)
	s.status(t, 422, "ends before it starts", "POST", "/freezes", `{"reason":"x","starts_at":"2026-01-09T00:00:00Z","ends_at":"2026-01-01T00:00:00Z"}`)
	s.status(t, 404, "an environment that is not there", "POST", "/freezes", `{"environment":"nope","reason":"x","starts_at":"2026-01-01T00:00:00Z","ends_at":"2026-01-09T00:00:00Z"}`)
	listing := s.status(t, 200, "list", "GET", "/freezes?environment=prod&state=current", "")
	if len(listed(listing.body)) != 1 {
		t.Errorf("list: %v", listing.body)
	}
}

func TestTheCheckReadsFreezesAndTheLiftOpensAgain(t *testing.T) {
	s := newServer(t)
	s.status(t, 201, "create prod", "POST", "/environments", `{"name":"prod"}`)
	created := s.status(t, 201, "set a freeze", "POST", "/freezes", yearEnd)
	check := s.status(t, 200, "check in the freeze", "GET", "/environments/prod/admission", "")
	if !is(check.body, "state", "refused") || !is(check.body, "reason", "frozen") || !is(nested(check.body, "freeze"), "reason", "Year-end freeze") {
		t.Errorf("check in the freeze: %v", check.body)
	}
	if got := s.status(t, 200, "check for a rollback", "GET", "/environments/prod/admission?purpose=rollback", ""); !is(got.body, "state", "open") || !is(got.body, "exempt", true) {
		t.Errorf("check for a rollback: %v", got.body)
	}
	if got := s.status(t, 200, "check after the freeze", "GET", "/environments/prod/admission?at=2026-02-01T00:00:00Z", ""); !is(got.body, "state", "open") {
		t.Errorf("check after the freeze: %v", got.body)
	}
	if got := s.call(t, "GET", "/environments/prod/admission?at=yesterday", ""); got.status != 400 && got.status != 422 {
		t.Errorf("check at a time that is not one: %d", got.status)
	}
	id := text(created.body, "id")
	s.statusAs(t, "maintainer", 404, "a maintainer lifts a freeze", "POST", "/freezes/"+id+"/lift", "{}")
	lifted := s.status(t, 200, "lift", "POST", "/freezes/"+id+"/lift", "{}")
	if !is(lifted.body, "state", "lifted") {
		t.Errorf("lift: %v", lifted.body)
	}
	s.status(t, 409, "lift twice", "POST", "/freezes/"+id+"/lift", "{}")
	s.status(t, 404, "lift an unknown freeze", "POST", "/freezes/"+uuid.NewString()+"/lift", "{}")
	if got := s.status(t, 200, "check after the lift", "GET", "/environments/prod/admission", ""); !is(got.body, "state", "open") {
		t.Errorf("check after the lift: %v", got.body)
	}
}

// A maintainer cannot make a production-like environment weaker by any route; an owner can. A tier read from a name is marked as guessed,
// confirmed by a person, and the answer of a check says it is a preview.
func TestTheRoutesThatLoosenAreAnOwnersAndAGuessIsConfirmed(t *testing.T) {
	s := newServer(t)
	s.statusAs(t, "maintainer", 403, "a maintainer makes production a dev tier", "POST", "/environments", `{"name":"production","tier":"dev"}`)
	s.statusAs(t, "maintainer", 403, "a maintainer makes it open", "POST", "/environments", `{"name":"prod-eu","protection":"open"}`)
	s.statusAs(t, "maintainer", 201, "a maintainer makes a plain production", "POST", "/environments", `{"name":"prod-us"}`)
	s.status(t, 201, "an owner makes a weaker one", "POST", "/environments", `{"name":"production","tier":"dev"}`)

	ensured := s.statusAs(t, "maintainer", 201, "ensure by a maintainer", "POST", "/environments/ensure", `{"name":"payments","tier":"dev"}`)
	if !is(ensured.body, "tier", "production") || !is(ensured.body, "tier_guessed", true) {
		t.Errorf("ensure takes the stricter tier and says it guessed: %v", ensured.body)
	}
	s.statusAs(t, "maintainer", 403, "a maintainer loosens the guess", "PUT", "/environments/payments/tier", `{"tier":"dev"}`, "If-Match", ensured.etag)
	confirmed := s.statusAs(t, "maintainer", 200, "a maintainer confirms it", "PUT", "/environments/payments/tier", `{"tier":"production"}`, "If-Match", ensured.etag)
	if !is(confirmed.body, "tier_guessed", false) || confirmed.etag == ensured.etag {
		t.Errorf("confirmed: %v", confirmed.body)
	}
	archive := s.statusAs(t, "maintainer", 403, "a maintainer archives production", "POST", "/environments/payments/archive", "{}", "If-Match", confirmed.etag)
	if !is(archive.body, "code", "forbidden") {
		t.Errorf("archive: %v", archive.body)
	}
	s.status(t, 200, "an owner archives it", "POST", "/environments/payments/archive", "{}", "If-Match", confirmed.etag)
	s.statusAs(t, "maintainer", 403, "a maintainer moves production first", "POST", "/environments/order", `{"names":["prod-us","payments","production"]}`)

	check := s.status(t, 200, "check", "GET", "/environments/prod-us/admission?purpose=rollback", "")
	if !is(check.body, "basis", "preview") || !is(check.body, "purpose", "rollback") {
		t.Errorf("the check is a preview: %v", check.body)
	}

	s.status(t, 422, "production cannot be made not production-like", "POST", "/tiers", `{"key":"production","label":"Prod","production_like":false}`)
	defaults := s.status(t, 200, "read the defaults", "GET", "/defaults", "")
	if !is(defaults.body, "change", "record") {
		t.Errorf("defaults: %v", defaults.body)
	}
	s.statusAs(t, "maintainer", 404, "a maintainer sets the defaults", "PUT", "/defaults", `{"change":"required","self_approval":"deny","emergency_rollback":"allow"}`)
	s.status(t, 400, "a default that is not one", "PUT", "/defaults", `{"change":"never"}`)
	if set := s.status(t, 200, "an owner sets the defaults", "PUT", "/defaults", `{"change":"required","self_approval":"deny","emergency_rollback":"allow"}`); !is(set.body, "change", "required") {
		t.Errorf("set: %v", set.body)
	}
	if check = s.status(t, 200, "check again", "GET", "/environments/prod-us/admission", ""); !is(nested(nested(check.body, "environment"), "effective"), "change", "required") {
		t.Errorf("the default reaches the effective settings: %v", check.body)
	}
	freeze := s.status(t, 201, "a freeze", "POST", "/freezes", `{"environment":"prod-us","reason":"audit","starts_at":"2026-01-07T00:00:00Z","ends_at":"2026-01-09T00:00:00Z"}`)
	if !is(freeze.body, "environment", "prod-us") || !is(freeze.body, "state", "active") {
		t.Errorf("freeze: %v", freeze.body)
	}
}
