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

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// flightServer is the module started with the queue of Station work, served over HTTP, with one Organization and a pool a Station joined.
type flightServer struct {
	*server
	pool  uuid.UUID
	scope tenancy.Scope
	units worktest.Units
	cell  *wall.Cell
	// sealer seals the messages of tests as the server does.
	sealer pipelines.MessageSealer
	fix    *stationsfix.Fixture
}

// The caller "reader" holds pipelines.read only; any other token of callers holds what the contract's roles give, here with the right to run.
var flightRoles = roles{byCaller: map[uuid.UUID][]string{
	person:     {"pipelines.read", "pipelines.create", "pipelines.admin", "pipelines.credentials", "pipelines.run"},
	maintainer: {"pipelines.read"},
}}

func newFlightServer(t *testing.T) *flightServer { return newFlightServerWith(t, pipelines.Module{}) }

// newFlightServerWith is newFlightServer with the module as given: one with a store of bytes of its own, say.
func newFlightServerWith(t *testing.T, mod pipelines.Module) *flightServer {
	t.Helper()
	return newFlightServerOn(t, mod, wall.Pool{}, func(tenancy.Scope) api.UnitAuthorizer { return flightRoles })
}

// newFlightServerOn is newFlightServerWith with the pool of connections and the Authorizer as given.
func newFlightServerOn(t *testing.T, mod pipelines.Module, size wall.Pool, authorizer func(tenancy.Scope) api.UnitAuthorizer) *flightServer {
	t.Helper()
	set, err := module.Load(mod, gitStub{}, identityStub{})
	if err != nil {
		t.Fatal(err)
	}
	keys := crypttest.New(t)
	participants := append([]tenancy.Participant{keys.Participant()}, set.Participants(clock.NewFake(fixedNow))...)
	man := pipelines.Module{}.Manifest()
	size.Participants, size.Settings = participants, set
	cell, _ := wall.NewCellWith(t, size,
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fix := stationsfix.New(t, cell, keys, scope, map[string]string{pipelines.KindPlanItem: pipelines.Name})
	pool, _ := fix.Provision(t)
	deps := moduletest.Deps()
	deps.Stations, deps.Crypt = fix.Units(), keys
	authz := authorizer(scope)
	deps.Authorizer, deps.Organizations = authz, api.CellOrganizations(cell) // the module asks what the door would answer
	if err = moduletest.Register(set, &deps); err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps)
	if err != nil {
		t.Fatal(err)
	}
	rec := recordtest.Memory()
	if err = errors.Join(api.DeclareKinds(rec.Registry()), set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: started.API(), Units: wall.Checker(t, cell), Organizations: api.CellOrganizations(cell), Authenticator: callers{now: fixedNow},
		Authorizer: authz, Clock: clock.NewFake(fixedNow),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Recorder: rec, Crypt: keys, Ready: started.Ready(),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	t.Cleanup(ts.Close)
	return &flightServer{server: &server{ts: ts}, pool: pool, scope: scope, cell: cell, fix: fix, sealer: crypttest.Sealer(t, keys, [2]string{"pipelines.test_failures", "message_sealed"}),
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell), Clock: clock.NewFake(fixedNow)}}
}

var keyCount int

// send sends a request as the caller to the Organization's API, with a fresh Idempotency-Key on a POST, and reads the answer.
func (s *flightServer) send(t *testing.T, token, method, path, body string) (answer, http.Header) {
	t.Helper()
	return s.sendWith(t, token, method, path, body)
}

// sendWith is send with more headers (name, value, name, value, ...): an If-Match, say.
func (s *flightServer) sendWith(t *testing.T, token, method, path, body string, headers ...string) (answer, http.Header) {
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
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if method == http.MethodPost && !strings.HasSuffix(path, "/pipelines/validate") { // a check takes no key
		keyCount++
		req.Header.Set("Idempotency-Key", fmt.Sprintf("flight-test-%d", keyCount))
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
	out := answer{status: res.StatusCode, body: map[string]any{}}
	if len(raw) > 0 && json.Unmarshal(raw, &out.body) != nil {
		out.body = map[string]any{"raw": string(raw)}
	}
	return out, res.Header
}

func (s *flightServer) pipeline(t *testing.T, name string, pool uuid.UUID) {
	t.Helper()
	body := fmt.Sprintf(`{"name":%q,"repository_url":"https://git.example.com/acme/%s.git"`, name, name)
	if pool != uuid.Nil {
		body += fmt.Sprintf(`,"pool_id":%q`, pool)
	}
	if got, _ := s.send(t, "owner", "POST", "/pipelines", body+"}"); got.status != 201 {
		t.Fatalf("make %s: %d %v", name, got.status, got.body)
	}
}

// clearPool takes the pool away from a pipeline, the one way there is to have a pipeline that names none.
func (s *flightServer) clearPool(t *testing.T, name string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, s.ts.URL+"/v1/organizations/acme/pipelines/"+name, strings.NewReader(`{"pool_id":""}`))
	if err != nil {
		t.Fatal(err)
	}
	for header, value := range map[string]string{"Authorization": "Bearer owner", "Content-Type": "application/json", "If-Match": "*"} {
		req.Header.Set(header, value)
	}
	res, err := s.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil || res.StatusCode != 200 {
		t.Fatalf("clear the pool of %s: %d %v", name, res.StatusCode, err)
	}
}

// A Flight is started over the wire with 201 and its location, and read back by that location, in the list of its pipeline and in the
// list of its steps. The body says the Flight is queued, why it waits and in words, who started it and at which ref.
func TestAFlightIsStartedAndReadOverTheWire(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	started, header := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{"ref":"release/1"}`)
	id := field(started.body, "id")
	if started.status != 201 || id == "" || field(started.body, "status") != "queued" || field(started.body, "ref") != "release/1" ||
		field(started.body, "wait_reason") != "definition_pending" || field(started.body, "wait") == "" || fmt.Sprint(started.body["number"]) != "1" {
		t.Fatalf("start: %d %v", started.status, started.body)
	}
	if got, want := header.Get("Location"), "/v1/organizations/acme/flights/"+id; got != want {
		t.Errorf("the location is %q, want %q", got, want)
	}
	by, ok := started.body["started_by"].(map[string]any)
	if !ok || field(by, "kind") != "person" || field(by, "id") != person.String() {
		t.Errorf("started_by: %v", started.body["started_by"])
	}
	if started.body["definition_id"] != nil || started.body["started_at"] != nil || started.body["finished_at"] != nil {
		t.Errorf("a queued Flight shows a definition or a time it has not got: %v", started.body)
	}
	s.readBack(t, started)
}

// readBack reads a started Flight by its id, in the list of its pipeline and in the list of its steps, as a caller that may only read.
func (s *flightServer) readBack(t *testing.T, started answer) {
	t.Helper()
	id := field(started.body, "id")
	read, _ := s.send(t, "maintainer", "GET", "/flights/"+id, "")
	if read.status != 200 || field(read.body, "id") != id || field(read.body, "pipeline_id") != field(started.body, "pipeline_id") {
		t.Errorf("read: %d %v", read.status, read.body)
	}
	listed, _ := s.send(t, "maintainer", "GET", "/pipelines/payments/flights", "")
	if got := items(listed.body); listed.status != 200 || len(got) != 1 || listed.body["next_cursor"] != nil {
		t.Errorf("list: %d %v", listed.status, listed.body)
	}
	steps, _ := s.send(t, "maintainer", "GET", "/flights/"+id+"/steps", "")
	if got, ok := steps.body["items"].([]any); steps.status != 200 || !ok || len(got) != 0 {
		t.Errorf("the steps of a Flight not planned: %d %v", steps.status, steps.body)
	}
}

// Every refusal of a start has its status: a pipeline with no pool, a ref that is not one, a pipeline that is not there, and a caller
// who may read but not run.
func TestAStartIsRefusedWithTheStatusOfItsReason(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	s.pipeline(t, "nopool", s.pool)
	s.clearPool(t, "nopool")
	for _, c := range []struct {
		token, path, body string
		want              int
	}{
		{"owner", "/pipelines/nopool/flights", `{}`, 422},
		{"owner", "/pipelines/payments/flights", `{"ref":"a..b"}`, 422},
		{"owner", "/pipelines/nothing/flights", `{}`, 404},
		{"maintainer", "/pipelines/payments/flights", `{}`, 404},
	} {
		if got, _ := s.send(t, c.token, "POST", c.path, c.body); got.status != c.want {
			t.Errorf("%s %s %s: %d %v, want %d", c.token, c.path, c.body, got.status, got.body, c.want)
		}
	}
	if page, _ := s.send(t, "owner", "GET", "/pipelines/payments/flights", ""); len(items(page.body)) != 0 {
		t.Errorf("a refused start left a Flight: %v", page.body)
	}
}

// A pipeline that holds its limit of open Flights refuses the next start as unprocessable, in words that name the limit.
func TestTheFlightLimitIsRefusedAsUnprocessable(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	if err := s.cell.SetModuleSetting(t.Context(), s.scope.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`); got.status != 201 {
		t.Fatalf("the first start: %d %v", got.status, got.body)
	}
	got, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`)
	if got.status != 422 || !strings.Contains(fmt.Sprint(got.body), "limit") {
		t.Errorf("the start past the limit: %d %v", got.status, got.body)
	}
}

// A Flight that is not there is not found, on the read and on the steps alike, and an id that is not an id never reaches the module: the
// contract refuses it as a bad request.
func TestAFlightThatIsNotThereIsNotFound(t *testing.T) {
	s := newFlightServer(t)
	for id, want := range map[string]int{uuid.NewString(): 404, "not-an-id": 400} {
		for _, path := range []string{"/flights/" + id, "/flights/" + id + "/steps"} {
			if got, _ := s.send(t, "owner", "GET", path, ""); got.status != want {
				t.Errorf("GET %s: %d %v, want %d", path, got.status, got.body, want)
			}
		}
	}
}

// The Flights are paged newest first by a cursor, and a cursor that is not the pipeline's own is refused as invalid.
func TestTheFlightListPagesAndRefusesABadCursor(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	for range 3 {
		if got, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`); got.status != 201 {
			t.Fatalf("start: %d %v", got.status, got.body)
		}
	}
	first, _ := s.send(t, "owner", "GET", "/pipelines/payments/flights?limit=2", "")
	numbers := func(a answer) (out []string) {
		for _, it := range items(a.body) {
			if obj, ok := it.(map[string]any); ok {
				out = append(out, fmt.Sprint(obj["number"]))
			}
		}
		return out
	}
	if got := numbers(first); !slices.Equal(got, []string{"3", "2"}) || field(first.body, "next_cursor") == "" {
		t.Fatalf("the first page: %v %v", numbers(first), first.body)
	}
	second, _ := s.send(t, "owner", "GET", "/pipelines/payments/flights?limit=2&cursor="+field(first.body, "next_cursor"), "")
	if got := numbers(second); !slices.Equal(got, []string{"1"}) || second.body["next_cursor"] != nil {
		t.Errorf("the second page: %v %v", got, second.body)
	}
	if got, _ := s.send(t, "owner", "GET", "/pipelines/payments/flights?cursor=garbage", ""); got.status != 400 {
		t.Errorf("a cursor that is not ours: %d %v", got.status, got.body)
	}
}

// seedSteps writes the attempts of the steps of a Flight as the planner of a later slice will, through the module's own query: build
// twice (the second waits for lint), and test.
func (s *flightServer) seedSteps(t *testing.T, flightID uuid.UUID) {
	t.Helper()
	if err := s.units.Do(actortest.User(t.Context(), person, uuid.New()), s.scope, false, func(ctx context.Context, u *work.Unit) error {
		q := pipelinesdb.New(u.Tx())
		for _, a := range []struct {
			step    string
			attempt int32
			status  string
			needs   string
		}{{"test", 1, "pending", `["build"]`}, {"build", 1, "failed", `[]`}, {"build", 2, "pending", `["lint"]`}} {
			if _, err := q.InsertStepAttempt(ctx, pipelinesdb.InsertStepAttemptParams{
				OrgID: u.Organization(), ID: uuid.New(), FlightID: flightID, Step: a.step, Attempt: a.attempt, Status: a.status, Needs: []byte(a.needs),
			}); err != nil {
				return err
			}
		}
		return u.Record(ctx, entry.Entry{Kind: pipelines.KindFlightStarted, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: flightID},
			Facts: map[string]any{"flight": flightID, "pipeline": uuid.New(), "number": int64(1), "ref": "main"}})
	}); err != nil {
		t.Fatal(err)
	}
}

// The attempts of the steps are paged by step name and attempt, each with its status and the steps it needs, and the cursor of the
// first page leads to the rest and nothing twice.
func TestTheStepsOfAFlightArePagedAndShowWhatTheyHold(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`)
	flightID, err := uuid.Parse(field(started.body, "id"))
	if err != nil {
		t.Fatal(err)
	}
	s.seedSteps(t, flightID)
	path := "/flights/" + flightID.String() + "/steps"
	describe := func(a answer) (out []string) {
		for _, it := range items(a.body) {
			if obj, ok := it.(map[string]any); ok {
				out = append(out, fmt.Sprintf("%s/%v/%s/%v", field(obj, "step"), obj["attempt"], field(obj, "status"), obj["needs"]))
			}
		}
		return out
	}
	first, _ := s.send(t, "owner", "GET", path+"?limit=2", "")
	if got := describe(first); first.status != 200 || !slices.Equal(got, []string{"build/1/failed/[]", "build/2/pending/[lint]"}) || field(first.body, "next_cursor") == "" {
		t.Fatalf("the first page: %d %v %v", first.status, describe(first), first.body)
	}
	second, _ := s.send(t, "owner", "GET", path+"?limit=2&cursor="+field(first.body, "next_cursor"), "")
	if got := describe(second); second.status != 200 || !slices.Equal(got, []string{"test/1/pending/[build]"}) || second.body["next_cursor"] != nil {
		t.Errorf("the second page: %d %v %v", second.status, describe(second), second.body)
	}
	if bad, _ := s.send(t, "owner", "GET", path+"?cursor=garbage", ""); bad.status != 400 {
		t.Errorf("a cursor that is not ours: %d %v", bad.status, bad.body)
	}
}

// A Flight is canceled over the wire by a caller who may start one: the answer says who canceled it, when, for what and why. A caller who may
// only read is told what they are told of a Flight that is not there, a reason of two lines is unprocessable, and the Flight is still open
// after both. A second cancel answers the first, and the reason of nobody.
func TestAFlightIsCanceledOverTheWire(t *testing.T) {
	s := newFlightServer(t)
	s.pipeline(t, "payments", s.pool)
	started, _ := s.send(t, "owner", "POST", "/pipelines/payments/flights", `{}`)
	at := "/flights/" + field(started.body, "id")
	for _, c := range []struct {
		token, body string
		want        int
	}{{"maintainer", `{}`, 404}, {"owner", `{"reason":"two\nlines"}`, 422}} {
		if got, _ := s.send(t, c.token, "POST", at+"/cancel", c.body); got.status != c.want {
			t.Errorf("%s %s: %d %v, want %d", c.token, c.body, got.status, got.body, c.want)
		}
	}
	if got, _ := s.send(t, "owner", "GET", at, ""); field(got.body, "status") != "queued" || fmt.Sprint(got.body["cancel_requested"]) != "false" || got.body["canceled_by"] != nil {
		t.Fatalf("a refused cancel changed the Flight: %v", got.body)
	}
	for _, reason := range []string{"The change was withdrawn.", "another"} {
		got, _ := s.send(t, "owner", "POST", at+"/cancel", fmt.Sprintf(`{"reason":%q}`, reason))
		if got.status != 200 || field(got.body, "cancel_requested_at") == "" || got.body["stopping"] != nil {
			t.Errorf("the cancel: %d %v", got.status, got.body)
		}
		for name, want := range map[string]string{
			"status": "canceled", "cancel_requested": "true", "cancel_reason": "The change was withdrawn.", "cancel_cause": "canceled", "cause": "canceled",
			"canceled_by": fmt.Sprint(map[string]any{"id": person.String(), "kind": "person"}),
		} {
			if have := fmt.Sprint(got.body[name]); have != want {
				t.Errorf("%s of a canceled Flight: %s, want %s", name, have, want)
			}
		}
	}
	if got, _ := s.send(t, "owner", "POST", "/flights/"+person.String()+"/cancel", ""); got.status != 404 {
		t.Errorf("a cancel of no Flight: %d %v", got.status, got.body)
	}
}
