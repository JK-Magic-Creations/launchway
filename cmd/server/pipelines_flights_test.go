package main

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

// flightsWorld is the real server over a database with two Organizations, whose callers hold the permissions listed: Alice runs the
// Stations and makes pipelines, a developer also starts Flights, a viewer only reads.
type flightsWorld struct {
	*stationWorld
	r     *running
	asked *[]string
}

func startFlights(t *testing.T) flightsWorld {
	t.Helper()
	s := newSetup(t)
	w := &stationWorld{t: t, setup: s, clk: clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))}
	w.scopes = organizations(t, s, w.clk, "acme", "globex")
	asked := new([]string)
	wire := wiring{
		clock: w.clk,
		hooksOf: func(ids *access.Service) (api.Authenticator, api.Authorizer) {
			roles := holds{asked: asked, byCaller: map[string][]string{
				alice:     {"stations.manage", "stations.read", "pipelines.read", "pipelines.create", "pipelines.admin", "pipelines.purge", "pipelines.run"},
				developer: {"pipelines.read", "pipelines.create", "pipelines.run"},
				viewer:    {"pipelines.read"},
			}}
			return peopleAndStations{ids}, stationsOrRoles{ids: ids, roles: roles}
		},
		composed: func(p *parts) {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.queues = append(w.queues, p.stations.queue)
			w.waiting = append(w.waiting, p.stations.waiters)
		},
	}
	return flightsWorld{stationWorld: w, r: startOn(t, s, wire), asked: asked}
}

const pipelinesPath = "/v1/organizations/acme/pipelines"

// flightOf is the answer of a Flight route, as the tests read it.
type flightOf struct {
	ID         string `json:"id"`
	PipelineID string `json:"pipeline_id"`
	Number     int64  `json:"number"`
	Status     string `json:"status"`
	WaitReason string `json:"wait_reason"`
	Wait       string `json:"wait"`
	Ref        string `json:"ref"`
	StartedBy  struct {
		Kind string `json:"kind"`
		ID   string `json:"id"`
	} `json:"started_by"`
	Deadline string `json:"deadline"`
}

// makePipeline makes the pipeline payments in acme, naming the pool when one is given.
func (f flightsWorld) makePipeline(pool uuid.UUID) {
	f.t.Helper()
	body := `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git"`
	if pool != uuid.Nil {
		body += `,"pool_id":"` + pool.String() + `"`
	}
	if status, text, _ := f.r.call("POST", pipelinesPath, developer, body+`}`, "Idempotency-Key", "make-payments-key"); status != 201 {
		f.t.Fatalf("make the pipeline: %d %s", status, text)
	}
}

func (f flightsWorld) start(who, key, body string) (int, string) {
	f.t.Helper()
	headers := []string{}
	if key != "" {
		headers = append(headers, "Idempotency-Key", key)
	}
	status, text, _ := f.r.call("POST", pipelinesPath+"/payments/flights", who, body, headers...)
	return status, text
}

func (f flightsWorld) decode(text string) flightOf {
	f.t.Helper()
	var out flightOf
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		f.t.Fatalf("a Flight: %v: %s", err, text)
	}
	return out
}

// A Flight is started through the API with a key and answers 201, queued, with the reason it waits. The plan work for the pipeline's
// pool is queued with it: a Station of the pool claims an item of the plan kind whose subject is the Flight. The Flight is read back
// by its id, listed under its pipeline, and has no steps yet.
func TestAFlightIsStartedThroughTheAPIAndWaitsForAStation(t *testing.T) {
	f := startFlights(t)
	st, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	status, text := f.start(developer, "start-payments-1", `{"ref":"release/1"}`)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	started := f.decode(text)
	if started.Status != "queued" || started.WaitReason != "definition_pending" || started.Wait == "" || started.Number != 1 || started.Ref != "release/1" ||
		started.StartedBy.Kind != "person" || started.StartedBy.ID != developer || started.Deadline == "" {
		t.Errorf("the Flight: %+v", started)
	}
	code, claimed := st.claim(f.r, "?wait=0")
	if code != 200 || len(claimed) != 1 || claimed[0].Kind != "pipelines.plan" || claimed[0].Subject.String() != started.ID {
		t.Fatalf("the Station claimed %d %+v, want the plan item of the Flight", code, claimed)
	}
	f.readBack(started)
	f.r.stop()
	<-f.r.done
}

// readBack reads a started Flight by its id, in the list of its pipeline and in the list of its steps, which is empty.
func (f flightsWorld) readBack(started flightOf) {
	t := f.t
	status, text, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+started.ID, viewer, "")
	if read := f.decode(text); status != 200 || read.ID != started.ID || read.Status != "queued" || read.PipelineID != started.PipelineID {
		t.Errorf("read: %d %s", status, text)
	}
	status, text, _ = f.r.call("GET", pipelinesPath+"/payments/flights", viewer, "")
	if status != 200 || !strings.Contains(text, started.ID) || strings.Contains(text, "next_cursor") {
		t.Errorf("list: %d %s", status, text)
	}
	status, text, _ = f.r.call("GET", "/v1/organizations/acme/flights/"+started.ID+"/steps", viewer, "")
	if status != 200 || !strings.Contains(strings.ReplaceAll(text, " ", ""), `"items":[]`) {
		t.Errorf("steps: %d %s", status, text)
	}
}

// A retried start with the same key answers the first Flight and makes no second; another key makes the next one; a start with no key is
// refused before anything is made.
func TestARetriedStartWithTheSameKeyMakesOneFlight(t *testing.T) {
	f := startFlights(t)
	_, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	status, text := f.start(developer, "start-payments-1", ``)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	first := f.decode(text)
	status, text = f.start(developer, "start-payments-1", ``)
	if again := f.decode(text); status != 201 || again.ID != first.ID || again.Number != 1 {
		t.Errorf("the retry: %d %s", status, text)
	}
	if status, _ = f.start(developer, "start-payments-1", `{"ref":"other"}`); status == 201 {
		t.Errorf("the same key with another request was accepted")
	}
	status, text = f.start(developer, "start-payments-2", ``)
	if second := f.decode(text); status != 201 || second.ID == first.ID || second.Number != 2 {
		t.Errorf("another key: %d %s", status, text)
	}
	if status, text = f.start(developer, "", ``); status < 400 || status >= 500 {
		t.Errorf("a start with no key: %d %s", status, text)
	}
	_, list, _ := f.r.call("GET", pipelinesPath+"/payments/flights", developer, "")
	if strings.Count(list, `"number"`) != 2 {
		t.Errorf("the pipeline holds %s, want two Flights", list)
	}
	f.r.stop()
	<-f.r.done
}

// A caller without pipelines.run is refused a start as for a pipeline that is not there and nothing is made; the same caller reads. A
// pipeline with no pool, one that is not there and a ref that is refused answer without making a Flight. Another Organization's
// Flight is the answer for one that is not there.
func TestTheRealServerRefusesAFlightStartToACallerWithoutPipelinesRun(t *testing.T) {
	f := startFlights(t)
	_, pool := f.joined(f.r, "acme")
	f.makePipeline(uuid.Nil)
	if status, text := f.start(developer, "start-no-pool", ``); status != 422 || !strings.Contains(text, "pool") {
		t.Errorf("a start of a pipeline with no pool: %d %s", status, text)
	}
	if status, text, _ := f.r.call("PATCH", pipelinesPath+"/payments", alice, `{"pool_id":"`+pool.String()+`"}`, "If-Match", "*"); status != 200 || !strings.Contains(text, pool.String()) {
		t.Fatalf("name the pool: %d %s", status, text)
	}
	if status, text, _ := f.r.call("PATCH", pipelinesPath+"/payments", alice, `{"pool_id":"not-a-pool"}`, "If-Match", "*"); status != 422 {
		t.Errorf("a pool that is not an id: %d %s", status, text)
	}
	for _, who := range []string{viewer, outsider} {
		if status, _ := f.start(who, "start-refused-"+who[len(who)-2:], ``); status != 404 {
			t.Errorf("a start by %s: %d", who, status)
		}
	}
	if status, text := f.start(developer, "start-bad-ref", `{"ref":"a..b"}`); status != 422 {
		t.Errorf("a bad ref: %d %s", status, text)
	}
	status, text, _ := f.r.call("POST", pipelinesPath+"/missing/flights", developer, ``, "Idempotency-Key", "start-missing-1")
	if status != 404 {
		t.Errorf("a start of a pipeline that is not there: %d %s", status, text)
	}
	if status, text = f.start(developer, "start-allowed-1", ``); status != 201 {
		t.Fatalf("a start by a developer: %d %s", status, text)
	}
	started := f.decode(text)
	if started.Number != 1 {
		t.Errorf("the refusals took numbers: the first Flight is number %d", started.Number)
	}
	f.otherOrganizationSeesNothing(started)
	if status, text, _ = f.r.call("GET", pipelinesPath+"/payments/flights", viewer, ""); status != 200 || !strings.Contains(text, started.ID) {
		t.Errorf("a viewer's list of the Flights: %d %s", status, text)
	}
	f.askedFor()
	f.r.stop()
	<-f.r.done
}

// otherOrganizationSeesNothing says a Flight of acme, and its steps, answer in globex as a Flight that is not there does.
func (f flightsWorld) otherOrganizationSeesNothing(started flightOf) {
	t := f.t
	foreign, foreignBody, _ := f.r.call("GET", "/v1/organizations/globex/flights/"+started.ID, alice, "")
	absent, absentBody, _ := f.r.call("GET", "/v1/organizations/globex/flights/"+uuid.NewString(), alice, "")
	check(t, foreign, []byte(foreignBody), 404, "a Flight of another Organization")
	sameProblem(t, "a Flight of another Organization", foreign, []byte(foreignBody), absent, []byte(absentBody))
	foreign, foreignBody, _ = f.r.call("GET", "/v1/organizations/globex/flights/"+started.ID+"/steps", alice, "")
	absent, absentBody, _ = f.r.call("GET", "/v1/organizations/globex/flights/"+uuid.NewString()+"/steps", alice, "")
	sameProblem(t, "the steps of a Flight of another Organization", foreign, []byte(foreignBody), absent, []byte(absentBody))
}

// askedFor says the authorizer was asked for the permission each Flight operation needs.
func (f flightsWorld) askedFor() {
	t := f.t
	for _, want := range []string{"pipelinesStartFlight pipelines.run", "pipelinesGetFlight pipelines.read", "pipelinesListFlights pipelines.read", "pipelinesListFlightSteps pipelines.read"} {
		if !slices.Contains(*f.asked, want) {
			t.Errorf("the authorizer was never asked %q", want)
		}
	}
}

// The role table of the served contract gives the permission to start a Flight to a developer and above and never to a viewer, who
// still reads, and the operation that starts a Flight asks for it.
func TestAViewerCannotStartAFlight(t *testing.T) {
	set, err := module.Load(modules(nil)...)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := servedContract(set)
	if err != nil {
		t.Fatal(err)
	}
	run, ok := doc.Permission("pipelines.run")
	if !ok || run.Held != contract.HeldInOrganization || !slices.Equal(run.Roles, []string{"developer", "maintainer", "owner"}) {
		t.Errorf("the permission to start a Flight: %+v, %v", run, ok)
	}
	read, ok := doc.Permission("pipelines.read")
	if !ok || !slices.Contains(read.Roles, "viewer") {
		t.Errorf("a viewer reads Flights: %+v, %v", read, ok)
	}
	asks := map[string]string{}
	for _, op := range doc.Operations() {
		asks[op.ID] = op.Permission
	}
	if asks["pipelinesStartFlight"] != "pipelines.run" || asks["pipelinesGetFlight"] != "pipelines.read" {
		t.Errorf("what the Flight operations ask for: %v", asks)
	}
}

// A pipeline with a Flight that has not ended is moved to the trash but not removed for good: the purge answers 409 as a conflict (not
// an internal error), says so in the problem, and leaves the pipeline in the trash. A cursor that is not one is refused on the lists.
func TestAPurgeOfAPipelineWithAnOpenFlightAnswersConflict(t *testing.T) {
	f := startFlights(t)
	_, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	if status, text := f.start(developer, "start-before-purge", ``); status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	_, _, head := f.r.call("GET", pipelinesPath+"/payments", alice, "")
	status, text, _ := f.r.call("DELETE", pipelinesPath+"/payments", alice, "", "If-Match", head.Get("ETag"))
	var trashed struct {
		ID   string `json:"id"`
		ETag string `json:"etag"`
	}
	if err := json.Unmarshal([]byte(text), &trashed); status != 200 || err != nil || trashed.ID == "" {
		t.Fatalf("trash: %d %s %v", status, text, err)
	}
	status, text, _ = f.r.call("POST", pipelinesPath+"/trash/"+trashed.ID+"/purge", alice, `{"confirm":"payments"}`, "If-Match", trashed.ETag)
	if status != 409 || !strings.Contains(text, "conflict") {
		t.Errorf("a purge with an open Flight: %d %s", status, text)
	}
	if _, text, _ = f.r.call("GET", pipelinesPath+"/trash", alice, ""); !strings.Contains(text, trashed.ID) {
		t.Errorf("the pipeline left the trash: %s", text)
	}
	f.r.stop()
	<-f.r.done
}

// A cursor that is not one is refused on the list of Flights and on the list of steps, as a bad request.
func TestACursorThatIsNotOneIsRefusedOnTheFlightLists(t *testing.T) {
	f := startFlights(t)
	_, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	status, text := f.start(developer, "start-for-cursors", ``)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	started := f.decode(text)
	for _, path := range []string{pipelinesPath + "/payments/flights", "/v1/organizations/acme/flights/" + started.ID + "/steps"} {
		if status, text, _ = f.r.call("GET", path+"?cursor=not-a-cursor", alice, ""); status != 400 || !strings.Contains(text, "invalid_cursor") {
			t.Errorf("%s with a bad cursor: %d %s", path, status, text)
		}
	}
	f.r.stop()
	<-f.r.done
}
