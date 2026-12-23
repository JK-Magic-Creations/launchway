package toggles_test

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
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
)

var (
	owner     = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")
	developer = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
	viewer    = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
)

// callers makes the caller of a request from its bearer token: a person in a browser, as a protected change needs one. Each has made a passkey assertion at the time the clock of the server
// stands at, but the token "stale", which is the owner whose last assertion is long ago.
type callers struct{ now time.Time }

func (c callers) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	id, at := owner, c.now
	switch token {
	case "developer":
		id = developer
	case "viewer":
		id = viewer
	case "stale":
		at = c.now.Add(-time.Hour)
	}
	return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaSession, AuthTime: at}, nil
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

// The owner holds every permission of the contract, a developer reads and manages, and a viewer only reads.
var contractRoles = roles{byCaller: map[uuid.UUID][]string{
	owner:     {"toggles.read", "toggles.manage", "toggles.protect"},
	developer: {"toggles.read", "toggles.manage"},
	viewer:    {"toggles.read"},
}}

// deliveryStub stands for the delivery module in the tests of this module, which only needs its lookups of environments: a module never
// imports another, and the two are tested together where the server composes them (cmd/server). It knows dev, staging and production
// (production-like) and old, which is archived; names are read in any case, and each has the id that stubEnvironment gives it.
type deliveryStub struct {
	// finds counts the lookups of an environment by its id, which a test of the cost of a check reads.
	finds *atomic.Int64
}

// stubEnvironments are the environments the stub knows.
var stubEnvironments = map[string]map[string]string{
	"dev":        {"production_like": "false", "archived": "false"},
	"staging":    {"production_like": "false", "archived": "false"},
	"production": {"production_like": "true", "archived": "false"},
	"old":        {"production_like": "false", "archived": "true"},
}

// stubEnvironment is the id of an environment of the stub.
func stubEnvironment(name string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceDNS, []byte("environment."+name))
}

func stubFound(name string) (module.Found, bool) {
	a, ok := stubEnvironments[name]
	if !ok {
		return module.Found{}, false
	}
	attrs := map[string]string{"id": stubEnvironment(name).String()}
	for k, v := range a {
		attrs[k] = v
	}
	return module.Found{Name: name, Attributes: attrs}, true
}

func (deliveryStub) Manifest() module.Manifest {
	return module.Manifest{
		Name: toggles.DeliveryName, Explain: "Stands for the delivery module in the tests of the toggles module.",
		Contract: []byte("tags:\n  - name: deliverystub\n    description: Stands for the delivery module in the tests of the toggles module.\n"),
		Lookups: []module.LookupKind{{Kind: toggles.LookupEnvironment, Explain: "Whether a name is an environment."},
			{Kind: toggles.LookupProduction, Explain: "Whether the Organization has a production-like environment."}},
	}
}

func (d deliveryStub) Start(_ context.Context, kit *module.Kit) error {
	return errors.Join(
		kit.Lookup(toggles.LookupEnvironment, func(_ context.Context, _ *work.Unit, id uuid.UUID) (module.Found, bool, error) {
			d.finds.Add(1)
			for name := range stubEnvironments {
				if stubEnvironment(name) == id {
					f, ok := stubFound(name)
					return f, ok, nil
				}
			}
			return module.Found{}, false, nil
		}),
		kit.Lookup(toggles.LookupProduction, func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
			return module.Found{Name: "production"}, true, nil // production is one of the stub's environments
		}),
		kit.LookupByKey(toggles.LookupEnvironment, func(_ context.Context, _ *work.Unit, name string) (module.Found, bool, error) {
			f, ok := stubFound(strings.ToLower(name))
			return f, ok, nil
		}),
	)
}

// unlimited lets every request through: the tests make more requests in a minute than a caller is allowed, and the rate limit is the API
// part's to test.
type unlimited struct{}

func (unlimited) Allow(context.Context, api.RateKey) api.RateDecision {
	return api.RateDecision{Allowed: true}
}

// server is the module loaded and started as the server does it, served over HTTP by the API part, with two Organizations.
type server struct {
	ts     *httptest.Server
	rec    *recordtest.MemoryRecorder
	cell   *wall.Cell
	acme   tenancy.Scope
	globex tenancy.Scope
	places *projects.Service
	finds  *atomic.Int64
	// url is the address of the database, to store what only an earlier build would.
	url string
}

func newServer(t *testing.T) *server {
	t.Helper()
	finds := &atomic.Int64{}
	set, err := module.Load(toggles.Module{}, deliveryStub{finds: finds})
	if err != nil {
		t.Fatal(err)
	}
	keys := crypttest.New(t)
	now := time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC)
	rec := recordtest.Memory()
	places, err := projects.New(projects.Config{Recorder: rec, Clock: clock.NewFake(now), Kinds: set.ResourceKinds()})
	if err != nil {
		t.Fatal(err)
	}
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(now))...)
	man := toggles.Module{}.Manifest()
	cell, appURL := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	deps := moduletest.Deps()
	deps.Authorizer, deps.Organizations, deps.Projects, deps.Crypt = contractRoles, api.CellOrganizations(cell), places.Units(), keys
	if deps.Graph, err = moduletest.GraphFor(set); err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	acme := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, acme)
	globex := wall.NewOrganization(t, cell, "globex")
	crypttest.Provision(t, keys, globex)
	if err = errors.Join(api.DeclareKinds(rec.Registry()), set.DeclareKinds(rec.Registry()), projects.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: callers{now: now},
		Authorizer: contractRoles, Limiter: unlimited{}, Clock: clock.NewFake(now),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &server{ts: ts, rec: rec, cell: cell, acme: acme, globex: globex, places: places, finds: finds, url: appURL}
}

type answer struct {
	status   int
	etag     string
	location string
	body     map[string]any
}

// defaultProject is the id of the default Project of the Organization with the slug.
func (s *server) defaultProject(org string) uuid.UUID {
	scope := s.acme
	if org == "globex" {
		scope = s.globex
	}
	return projects.DefaultID(scope.Organization().ID())
}

// project makes a Project of acme with the name, in the name of the owner, and answers its id.
func (s *server) project(t *testing.T, name string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	ctx := actortest.User(t.Context(), owner, uuid.New())
	err := s.rec.InOrg(ctx, s.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		p, err := s.places.Create(ctx, tx, s.acme, uuid.Nil, name)
		id = p.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// call sends a request as the owner to the toggle routes of the default Project of acme and reads the answer.
func (s *server) call(t *testing.T, method, path, body string, header ...string) answer {
	t.Helper()
	return s.callAs(t, "owner", "acme", method, path, body, header...)
}

func (s *server) callAs(t *testing.T, token, org, method, path, body string, header ...string) answer {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	base := "/projects/" + s.defaultProject(org).String()
	if project, rest, found := strings.Cut(path, "@"); found {
		// A path that names another Project: "<id>@/toggles/...", or "all@/toggles" for the list across the Projects.
		base = "/projects/" + project
		if project == "all" {
			base = ""
		}
		path = rest
	}
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/"+org+"/toggles"+base+path, rd)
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

// status sends a request as the owner and holds the answer to the status.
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
	got := s.callAs(t, token, "acme", method, path, body, header...)
	if got.status != want {
		t.Errorf("%s: %d %v, want %d", what, got.status, got.body, want)
	}
	return got
}

// facts of the entries of the ledger of a kind, in order.
func (s *server) facts(kind string) []map[string]any {
	var out []map[string]any
	for _, e := range s.rec.Entries() {
		if string(e.Kind) != kind {
			continue
		}
		f := map[string]any{}
		if json.Unmarshal(e.Facts, &f) == nil {
			out = append(out, f)
		}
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

// yes and no say whether a value of an answer is the boolean.
func yes(v any) bool { b, ok := v.(bool); return ok && b }

func no(v any) bool { b, ok := v.(bool); return ok && !b }

// keyAt is the key of the i-th toggle of a page.
func keyAt(body map[string]any, i int) string {
	items := listed(body)
	if i >= len(items) {
		return ""
	}
	item, ok := items[i].(map[string]any)
	if !ok {
		return ""
	}
	return text(item, "key")
}
