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
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
)

var (
	owner     = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")
	developer = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
	viewer    = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
)

// callers makes the caller of a request from its bearer token. Each has made a passkey assertion at the time the clock of the server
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
	return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaToken, AuthTime: at}, nil
}

type roles struct{ byCaller map[uuid.UUID][]string }

func (h roles) Authorize(_ context.Context, req api.AuthzRequest) error {
	if slices.Contains(h.byCaller[req.Principal.ID], req.Permission) {
		return nil
	}
	return api.ErrDenied
}

// The owner holds every permission of the contract, a developer reads and manages, and a viewer only reads.
var contractRoles = roles{byCaller: map[uuid.UUID][]string{
	owner:     {"toggles.read", "toggles.manage", "toggles.protect"},
	developer: {"toggles.read", "toggles.manage"},
	viewer:    {"toggles.read"},
}}

// deliveryStub stands for the delivery module in the tests of this module, which only needs its lookup of an environment: a module never
// imports another, and the two are tested together where the server composes them (cmd/server). It knows dev, staging and production
// (production-like) and old, which is archived; names are read in any case.
type deliveryStub struct{}

func (deliveryStub) Manifest() module.Manifest {
	return module.Manifest{
		Name: toggles.DeliveryName, Explain: "Stands for the delivery module in the tests of the toggles module.",
		Contract: []byte("tags:\n  - name: deliverystub\n    description: Stands for the delivery module in the tests of the toggles module.\n"),
		Lookups:  []module.LookupKind{{Kind: toggles.LookupEnvironment, Explain: "Whether a name is an environment."}},
	}
}

func (deliveryStub) Start(_ context.Context, kit *module.Kit) error {
	return errors.Join(
		kit.Lookup(toggles.LookupEnvironment, func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
			return module.Found{}, false, nil
		}),
		kit.LookupByKey(toggles.LookupEnvironment, func(_ context.Context, _ *work.Unit, name string) (module.Found, bool, error) {
			attrs := map[string]map[string]string{
				"dev":        {"production_like": "false", "archived": "false"},
				"staging":    {"production_like": "false", "archived": "false"},
				"production": {"production_like": "true", "archived": "false"},
				"old":        {"production_like": "false", "archived": "true"},
			}
			n := strings.ToLower(name)
			a, ok := attrs[n]
			return module.Found{Name: n, Attributes: a}, ok, nil
		}),
	)
}

// server is the module loaded and started as the server does it, served over HTTP by the API part, with two Organizations.
type server struct {
	ts   *httptest.Server
	rec  *recordtest.MemoryRecorder
	cell *wall.Cell
	acme tenancy.Scope
}

func newServer(t *testing.T) *server {
	t.Helper()
	set, err := module.Load(toggles.Module{}, deliveryStub{})
	if err != nil {
		t.Fatal(err)
	}
	keys := crypttest.New(t)
	now := time.Date(2026, 1, 7, 12, 0, 0, 0, time.UTC)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(now))...)
	man := toggles.Module{}.Manifest()
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: participants, Settings: set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	deps := moduletest.Deps()
	deps.Authorizer, deps.Organizations = contractRoles, api.CellOrganizations(cell)
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	acme := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, acme)
	crypttest.Provision(t, keys, wall.NewOrganization(t, cell, "globex"))
	rec := recordtest.Memory()
	if err = errors.Join(api.DeclareKinds(rec.Registry()), set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: callers{now: now},
		Authorizer: contractRoles, Clock: clock.NewFake(now),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &server{ts: ts, rec: rec, cell: cell, acme: acme}
}

type answer struct {
	status   int
	etag     string
	location string
	body     map[string]any
}

// call sends a request as the owner to the Organization's toggle routes and reads the answer.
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
	req, err := http.NewRequestWithContext(t.Context(), method, s.ts.URL+"/v1/organizations/"+org+"/toggles"+path, rd)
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
