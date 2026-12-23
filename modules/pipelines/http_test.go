package pipelines_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// server is the module loaded and started as the server does it, served over HTTP by the API part, with one Organization.
type server struct {
	ts *httptest.Server
}

// maintainer is the caller that holds the permissions of the maintainer role: all of them but pipelines.purge, which the contract gives
// to the owner alone. The bearer token "maintainer" makes that caller; any other token is the owner.
var maintainer = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")

// callers makes the caller of a request from its bearer token. Each has made a passkey assertion at the time the clock of the server
// stands at, but the token "stale", which is the owner whose last assertion is long ago. Each came in with a session, but the token
// "apitoken", which is the owner with an API token, and "apitoken-maintainer", the maintainer with one.
type callers struct{ now time.Time }

func (c callers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	id := person
	if token == "maintainer" || token == "apitoken-maintainer" {
		id = maintainer
	}
	at := c.now
	if token == "stale" {
		at = c.now.Add(-time.Hour)
	}
	via := entry.ViaSession
	if strings.HasPrefix(token, "apitoken") {
		via = entry.ViaToken
	}
	p := api.Principal{ID: id, Kind: entry.ActorPerson, Via: via, AuthTime: at}
	if token == "provider" { // signed in a moment ago, by the word of an identity provider
		p.Provider = uuid.New()
	}
	return p, nil
}

// roles holds the permissions each caller has in the Organization, as the contract's roles give them.
type roles struct {
	byCaller map[uuid.UUID][]string
}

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
	person:     {"pipelines.read", "pipelines.create", "pipelines.admin", "pipelines.credentials", "pipelines.purge", "secrets.grant"},
	maintainer: {"pipelines.read", "pipelines.create", "pipelines.admin"},
}}

func newServer(t *testing.T) *server {
	t.Helper()
	set, err := module.Load(pipelines.Module{}, gitStub{}, identityStub{})
	if err != nil {
		t.Fatal(err)
	}
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(time.Now()))...)
	man := pipelines.Module{}.Manifest()
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	deps := moduletest.Deps()
	deps.Crypt = keys
	deps.Authorizer, deps.Organizations = contractRoles, api.CellOrganizations(cell) // the module asks what the door would answer
	if err = moduletest.Register(set, &deps); err != nil {
		t.Fatal(err)
	}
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
		Modules: started.API(), Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: callers{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		Authorizer: contractRoles, Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)),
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
	status int
	etag   string
	body   map[string]any
}

// call sends a request as the owner to the Organization's pipeline routes and reads the answer.
func (s *server) call(t *testing.T, method, path, body string, header ...string) answer {
	t.Helper()
	return s.callAs(t, "owner", method, path, body, header...)
}

// callAs sends a request as the caller whose bearer token is given (see callers).
func (s *server) callAs(t *testing.T, token, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/acme/pipelines"+path, rd)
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

const payments = `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git","credential":{"store":"vault","key":"apps/git/robot","field":"token"}}`

// The routes answer with the status and the ETag the contract names: a creation is 201 with its location, a read carries the version,
// a change needs If-Match and refuses a stale version, and a second pipeline of the same name is a conflict.
func TestThePipelineRoutesAnswerAsTheContractNames(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	if created.status != 201 || created.etag == "" || created.body["name"] != "payments" {
		t.Fatalf("create: %d %v", created.status, created.body)
	}
	if got := s.call(t, "POST", "", payments); got.status != 409 {
		t.Errorf("a second payments: %d %v", got.status, got.body)
	}
	read := s.call(t, "GET", "/payments", "")
	if read.status != 200 || read.etag != created.etag {
		t.Errorf("read: %d etag %q", read.status, read.etag)
	}
	if got := s.call(t, "PATCH", "/payments", `{"default_branch":"release"}`); got.status != 428 {
		t.Errorf("a change with no If-Match: %d", got.status)
	}
	if got := s.call(t, "PATCH", "/payments", `{"default_branch":"release"}`, "If-Match", `"stale"`); got.status != 412 {
		t.Errorf("a change with a stale If-Match: %d", got.status)
	}
	changed := s.call(t, "PATCH", "/payments", `{"default_branch":"release"}`, "If-Match", created.etag)
	if changed.status != 200 || changed.body["default_branch"] != "release" || changed.etag == created.etag {
		t.Errorf("change: %d %v", changed.status, changed.body)
	}
}

// A repository address that holds a password or a user name is refused as unprocessable. A reference with no key does not fit the
// contract, so it is refused as a bad request before the module sees it.
func TestAValueThatIsNotAReferenceIsRefused(t *testing.T) {
	s := newServer(t)
	for _, body := range []string{
		`{"name":"a","repository_url":"https://token@git.example.com/a.git"}`,
		`{"name":"b","repository_url":"ssh://git:pw@git.example.com/b.git"}`,
	} {
		if got := s.call(t, "POST", "", body); got.status != 422 {
			t.Errorf("%s: %d %v", body, got.status, got.body)
		}
	}
	if got := s.call(t, "POST", "", `{"name":"c","repository_url":"https://git.example.com/c.git","credential":{"store":"vault"}}`); got.status != 400 {
		t.Errorf("a reference with no key: %d %v", got.status, got.body)
	}
}

// The trash is the delete style of the module: a delete moves the pipeline to it, a purge needs the name typed, and a restore brings
// the pipeline back under its name.
func TestTheTrashRoutesFollowTheDeleteStyle(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	trashed := s.call(t, "DELETE", "/payments", "", "If-Match", created.etag)
	if trashed.status != 200 || trashed.body["etag"] == nil {
		t.Fatalf("delete: %d %v", trashed.status, trashed.body)
	}
	if got := s.call(t, "GET", "/payments", ""); got.status != 404 {
		t.Errorf("a trashed pipeline is read: %d", got.status)
	}
	page := s.call(t, "GET", "/trash", "")
	items, ok := page.body["items"].([]any)
	if page.status != 200 || !ok || len(items) != 1 {
		t.Fatalf("the trash: %d %v", page.status, page.body)
	}
	id, idOK := trashed.body["id"].(string)
	etag, etagOK := trashed.body["etag"].(string)
	if !idOK || !etagOK {
		t.Fatalf("the trashed pipeline has no id or etag: %v", trashed.body)
	}
	if got := s.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"not-it"}`, "If-Match", etag); got.status != 422 {
		t.Errorf("a purge without the name typed: %d", got.status)
	}
	restored := s.call(t, "POST", "/trash/"+id+"/restore", "{}", "If-Match", etag)
	if restored.status != 200 || restored.body["name"] != "payments" {
		t.Errorf("restore: %d %v", restored.status, restored.body)
	}
}

// field is the text of a field of a body, or empty when the field is missing or is not text.
func field(body map[string]any, key string) string {
	v, ok := body[key].(string)
	if !ok {
		return ""
	}
	return v
}

// items is the list of a page's items, or nil when the page has none.
func items(body map[string]any) []any {
	v, ok := body["items"].([]any)
	if !ok {
		return nil
	}
	return v
}

// The list pages by name with a cursor, and a name that is not there is not found.
func TestTheListPagesAnswer(t *testing.T) {
	s := newServer(t)
	for _, name := range []string{"charlie", "alpha", "bravo"} {
		s.call(t, "POST", "", `{"name":"`+name+`","repository_url":"https://git.example.com/acme/`+name+`.git"}`)
	}
	first := s.call(t, "GET", "?limit=2", "")
	if first.status != 200 || len(items(first.body)) != 2 || field(first.body, "next_cursor") == "" {
		t.Fatalf("the first page: %d %v", first.status, first.body)
	}
	if obj, ok := items(first.body)[0].(map[string]any); !ok || field(obj, "name") != "alpha" {
		t.Errorf("the first page does not start with alpha: %v", items(first.body)[0])
	}
	second := s.call(t, "GET", "?limit=2&cursor="+field(first.body, "next_cursor"), "")
	if second.status != 200 || len(items(second.body)) != 1 || second.body["next_cursor"] != nil {
		t.Errorf("the second page: %d %v", second.status, second.body)
	}
	if got := s.call(t, "GET", "/nothing", ""); got.status != 404 {
		t.Errorf("a pipeline that is not there: %d", got.status)
	}
}

// The archive mark is set and cleared by its own routes, and a stale If-Match is refused.
func TestTheArchiveRoutesAnswer(t *testing.T) {
	s := newServer(t)
	s.call(t, "POST", "", payments)
	read := s.call(t, "GET", "/payments", "")
	archived := s.call(t, "POST", "/payments/archive", "", "If-Match", read.etag)
	if archived.status != 200 || fmt.Sprint(archived.body["archived"]) != "true" {
		t.Errorf("archive: %d %v", archived.status, archived.body)
	}
	if got := s.call(t, "POST", "/payments/unarchive", "", "If-Match", read.etag); got.status != 412 {
		t.Errorf("unarchive with the version before the archive: %d", got.status)
	}
	back := s.call(t, "POST", "/payments/unarchive", "", "If-Match", archived.etag)
	if back.status != 200 || fmt.Sprint(back.body["archived"]) != "false" {
		t.Errorf("unarchive: %d %v", back.status, back.body)
	}
}

// The settings are the empty object: a key is refused at the boundary, and the empty object changes nothing, so the version holds.
func TestTheSettingsAreTheEmptyObjectOverTheWire(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	// The contract's settings are a closed empty object, so a key does not fit it and is refused at the boundary.
	if got := s.call(t, "PATCH", "/payments", `{"settings":{"a":1}}`, "If-Match", created.etag); got.status != 400 {
		t.Errorf("settings with a key: %d %v", got.status, got.body)
	}
	same := s.call(t, "PATCH", "/payments", `{"settings":{}}`, "If-Match", created.etag)
	if same.status != 200 || same.etag != created.etag {
		t.Errorf("the empty settings changed the pipeline: %d %q", same.status, same.etag)
	}
}

// A pipeline in the trash is listed there; a restore under a name another pipeline holds is a conflict; a purge removes it for good.
func TestThePurgeRoutesAnswer(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	trashed := s.call(t, "DELETE", "/payments", "", "If-Match", created.etag)
	id, etag := field(trashed.body, "id"), field(trashed.body, "etag")
	s.call(t, "POST", "", payments)
	if got := s.call(t, "POST", "/trash/"+id+"/restore", "{}", "If-Match", etag); got.status != 409 {
		t.Errorf("a restore under a taken name: %d %v", got.status, got.body)
	}
	if got := s.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"payments"}`, "If-Match", "\"stale\""); got.status != 412 {
		t.Errorf("a purge with a stale If-Match: %d", got.status)
	}
	if got := s.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"payments"}`, "If-Match", etag); got.status != 204 {
		t.Errorf("a purge: %d %v", got.status, got.body)
	}
	if page := s.call(t, "GET", "/trash", ""); len(items(page.body)) != 0 {
		t.Errorf("the trash after the purge: %v", page.body)
	}
}

// An address that holds a credential is refused on a creation and on a change, in each form it can take: a query, a fragment, a
// user name or a password in the address, and a user other than git in the form user@host:path. A refusal leaves the pipeline as it was.
func TestAnAddressThatHoldsACredentialIsRefusedOnCreateAndChange(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	for _, addr := range []string{
		"https://git.example.com/acme/payments.git?private_token=test-only-not-a-secret",
		"https://git.example.com/acme/payments.git#test-only-not-a-secret",
		"https://token@git.example.com/acme/payments.git",
		"http://git.example.com/acme/payments.git?private_token=test-only-not-a-secret",
		"ssh://git@git.example.com/acme/payments.git?private_token=test-only-not-a-secret",
		"ssh://git@git.example.com/acme/payments.git#test-only-not-a-secret",
		"ssh://git:test-only-not-a-secret@git.example.com/acme/payments.git",
		"git@git.example.com:acme/payments.git?private_token=test-only-not-a-secret",
		"git@git.example.com:acme/payments.git#test-only-not-a-secret",
		"bob@git.example.com:acme/payments.git",
	} {
		body := fmt.Sprintf(`{"name":"payments-two","repository_url":%q}`, addr)
		if got := s.call(t, "POST", "", body); got.status != 422 {
			t.Errorf("a creation with %s: %d %v", addr, got.status, got.body)
		}
		change := fmt.Sprintf(`{"repository_url":%q}`, addr)
		if got := s.call(t, "PATCH", "/payments", change, "If-Match", created.etag); got.status != 422 {
			t.Errorf("a change to %s: %d %v", addr, got.status, got.body)
		}
	}
	read := s.call(t, "GET", "/payments", "")
	if read.status != 200 || read.etag != created.etag || field(read.body, "repository_url") != "https://git.example.com/acme/payments.git" {
		t.Errorf("the pipeline after the refusals: %d etag %q %v", read.status, read.etag, read.body)
	}
}

// Only the owner purges a pipeline of the trash: the maintainer is refused and the pipeline stays in the trash, and the owner's purge
// then removes it.
func TestOnlyTheOwnerPurgesATrashedPipeline(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	trashed := s.call(t, "DELETE", "/payments", "", "If-Match", created.etag)
	id, etag := field(trashed.body, "id"), field(trashed.body, "etag")
	if got := s.callAs(t, "maintainer", "POST", "/trash/"+id+"/purge", `{"confirm":"payments"}`, "If-Match", etag); got.status != 404 {
		t.Errorf("a purge by the maintainer: %d %v", got.status, got.body)
	}
	if page := s.call(t, "GET", "/trash", ""); len(items(page.body)) != 1 {
		t.Errorf("the trash after the maintainer's refusal: %v", page.body)
	}
	if got := s.call(t, "POST", "/trash/"+id+"/purge", `{"confirm":"payments"}`, "If-Match", etag); got.status != 204 {
		t.Errorf("a purge by the owner: %d %v", got.status, got.body)
	}
	if page := s.call(t, "GET", "/trash", ""); len(items(page.body)) != 0 {
		t.Errorf("the trash after the owner's purge: %v", page.body)
	}
}

// rawAs is callAs for the routes of the Organization that are not under /pipelines: path is what follows /v1/organizations/acme.
func (s *server) rawAs(t *testing.T, token, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/acme"+path, rd)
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
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := answer{status: res.StatusCode, etag: res.Header.Get("ETag")}
	if len(raw) > 0 && json.Unmarshal(raw, &out.body) != nil {
		t.Fatalf("the answer is not JSON: %s", raw)
	}
	return out
}
