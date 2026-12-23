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
	// wire is what the server was started with, for one that is started again.
	wire wiring
}

func startFlights(t *testing.T) flightsWorld { return startFlightsWith(t) }

// startFlightsWith is startFlights with settings of modules given to the server as -setting arguments (module.name=value).
func startFlightsWith(t *testing.T, settings ...string) flightsWorld {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	f := startFlightsAt(t, clk, settings...)
	f.clk = clk
	return f
}

// startFlightsAt is startFlightsWith by a clock of the test's choice.
func startFlightsAt(t *testing.T, clk clock.Clock, settings ...string) flightsWorld {
	t.Helper()
	s := newSetup(t)
	for _, v := range settings {
		s.args = append(slices.Clone(s.args), "-setting", v)
	}
	w := &stationWorld{t: t, setup: s}
	w.scopes = organizations(t, s, clk, "acme", "globex")
	asked := new([]string)
	wire := wiring{
		clock:      clk,
		itemsEvery: time.Second, // what the queue lost is handed to its module this often
		hooksOf: func(ids *access.Service) (api.Authenticator, api.UnitAuthorizer) {
			roles := holds{asked: asked, byCaller: map[string][]string{
				alice:     {"project.create", "project.place", "project.read", "variables.read", "variables.manage", "variables.write", "stations.manage", "stations.read", "pipelines.read", "pipelines.create", "pipelines.admin", "pipelines.credentials", "pipelines.purge", "pipelines.run"},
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
			w.parts = append(w.parts, p)
		},
	}
	return flightsWorld{stationWorld: w, r: startOn(t, s, wire), asked: asked, wire: wire}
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
	f.makePipeline(pool)
	if status, text, _ := f.r.call("PATCH", pipelinesPath+"/payments", alice, `{"pool_id":""}`, "If-Match", "*"); status != 200 {
		t.Fatalf("clear the pool: %d %s", status, text)
	}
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
	set, err := module.Load(modules(nil, "", "")...)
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

// A fake Station takes a Flight from waiting for its definition to waiting for a Station with its steps made, through the module's own
// routes on the real server: it claims the plan item, reads where the definition is (a credential reference, never a value), and reports
// the commit and the text. The Flight then records the commit and the definition, the steps are listed with the roots queued, and the
// step items are in the pool's queue.
func TestAStationPlansAFlightThroughTheModulesRoutesOnTheRealServer(t *testing.T) {
	f := startFlights(t)
	st, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	_, text := f.start(developer, "start-plan-1", ``)
	started := f.decode(text)
	status, claimed := st.claim(f.r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Kind != "pipelines.plan" {
		t.Fatalf("claim: %d %+v", status, claimed)
	}
	base := "/v1/organizations/acme/flight-work/" + claimed[0].Item.String()
	f.readPlanWork(st, base, claimed[0].Fence)
	f.reportPlan(st, base, claimed[0].Fence)
	f.readPlanned(started.ID)
	status, claimed = st.claim(f.r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Kind != "pipelines.step" {
		t.Errorf("the step item: %d %+v", status, claimed)
	}
	f.r.stop()
	<-f.r.done
}

// readPlanWork is the Station's read of where the definition is, and a read under another fence.
func (f flightsWorld) readPlanWork(st *program, base string, fence int64) {
	f.t.Helper()
	status, held := st.do(f.r, "PUT", base+"/plan", map[string]int64{"fence": fence})
	if status != 200 || !strings.Contains(string(held), `"repository_url":"https://git.example.com/acme/payments.git"`) || !strings.Contains(string(held), `"ref":"main"`) {
		f.t.Fatalf("the held plan: %d %s", status, held)
	}
	if status, _ = st.do(f.r, "PUT", base+"/plan", map[string]int64{"fence": fence + 1}); status != 409 {
		f.t.Errorf("a read under another fence: %d", status)
	}
}

// reportPlan is the Station's report of the commit and the text, and the same report again.
func (f flightsWorld) reportPlan(st *program, base string, fence int64) {
	f.t.Helper()
	result := map[string]any{
		"fence": fence, "outcome": "succeeded", "code": "read", "commit": strings.Repeat("ab", 20), "ref_kind": "branch",
		"definition": "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n  test: {run: make test, needs: build}\n",
	}
	if status, body := st.do(f.r, "PUT", base+"/plan-result", result); status != 200 || !strings.Contains(string(body), `"replayed":false`) {
		f.t.Fatalf("the plan result: %d %s", status, body)
	}
	if status, body := st.do(f.r, "PUT", base+"/plan-result", result); status != 200 || !strings.Contains(string(body), `"replayed":true`) {
		f.t.Errorf("the plan result again: %d %s", status, body)
	}
}

// readPlanned reads the Flight and its steps after the report.
func (f flightsWorld) readPlanned(id string) {
	f.t.Helper()
	_, flightText, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id, viewer, "")
	for _, want := range []string{`"status":"queued"`, `"wait_reason":"no_station"`, `"commit":"` + strings.Repeat("ab", 20) + `"`, `"definition_id"`, `"ref_kind":"branch"`} {
		if !strings.Contains(strings.ReplaceAll(flightText, " ", ""), want) {
			f.t.Errorf("the Flight lacks %s: %s", want, flightText)
		}
	}
	_, stepsText, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id+"/steps", viewer, "")
	var steps struct {
		Items []struct{ Step, Status string } `json:"items"`
	}
	if err := json.Unmarshal([]byte(stepsText), &steps); err != nil || len(steps.Items) != 2 || steps.Items[0].Step != "build" || steps.Items[0].Status != "queued" || steps.Items[1].Status != "pending" {
		f.t.Errorf("the steps: %v: %s", err, stepsText)
	}
}

// A fake Station runs a three-step graph through the module's step routes on the real server: it reads each step, reports the first as
// succeeded and the second as failed, and the third, which needed the second, is skipped; the Flight ends failed with the step's cause.
func TestAStationRunsAGraphWithOneFailureToFailedWithTheRightSkips(t *testing.T) {
	f := startFlights(t)
	st, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	_, text := f.start(developer, "start-run-1", ``)
	started := f.decode(text)
	status, claimed := st.claim(f.r, "?wait=0")
	if status != 200 || len(claimed) != 1 {
		t.Fatalf("claim: %d %+v", status, claimed)
	}
	base := "/v1/organizations/acme/flight-work/" + claimed[0].Item.String()
	src := "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n  test: {run: make test, needs: build}\n  ship: {run: make ship, needs: test}\n"
	if status, body := st.do(f.r, "PUT", base+"/plan-result", map[string]any{"fence": claimed[0].Fence, "outcome": "succeeded", "code": "read",
		"commit": strings.Repeat("cd", 20), "ref_kind": "branch", "definition": src}); status != 200 {
		t.Fatalf("plan: %d %s", status, body)
	}
	f.runStep(st, "build", map[string]any{"outcome": "succeeded", "code": "ok", "image_digest": "sha256:" + strings.Repeat("0a", 32)})
	f.runStep(st, "test", map[string]any{"outcome": "failed", "code": "script_exit", "exit_code": 2})
	_, stepsText, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+started.ID+"/steps", viewer, "")
	for _, want := range []string{`"step":"ship"`, `"skip_kind":"upstream"`, `"cause":"script_exit"`, `"exit_code":2`} {
		if !strings.Contains(strings.ReplaceAll(stepsText, " ", ""), want) {
			t.Errorf("the steps lack %s: %s", want, stepsText)
		}
	}
	_, flightText, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+started.ID, viewer, "")
	if flat := strings.ReplaceAll(flightText, " ", ""); !strings.Contains(flat, `"status":"failed"`) || !strings.Contains(flat, `"cause":"step_failed"`) {
		t.Errorf("the Flight: %s", flightText)
	}
	f.r.stop()
	<-f.r.done
}

// runStep claims the next step item, reads it, checks it is the step named, and reports the result.
func (f flightsWorld) runStep(st *program, name string, result map[string]any) {
	f.t.Helper()
	status, claimed := st.claim(f.r, "?wait=0")
	if status != 200 || len(claimed) != 1 || claimed[0].Kind != "pipelines.step" {
		f.t.Fatalf("claim %s: %d %+v", name, status, claimed)
	}
	base := "/v1/organizations/acme/flight-work/" + claimed[0].Item.String()
	status, held := st.do(f.r, "PUT", base+"/step", map[string]int64{"fence": claimed[0].Fence})
	if status != 200 || !strings.Contains(string(held), `"step":"`+name+`"`) || !strings.Contains(string(held), strings.Repeat("cd", 20)) {
		f.t.Fatalf("read %s: %d %s", name, status, held)
	}
	result["fence"] = claimed[0].Fence
	if status, body := st.do(f.r, "PUT", base+"/step-result", result); status != 200 {
		f.t.Fatalf("report %s: %d %s", name, status, body)
	}
}

// The Station's own client says what it runs, so a step with a service reaches it whole; a Station that says nothing, as an older one does,
// is given commands that say it must be updated.
func TestAStepWithServicesReachesOnlyAStationThatSaysItRunsThem(t *testing.T) {
	for name, c := range map[string]struct {
		headers []string
		want    string
	}{
		"an older Station": {nil, "This Station is older than the server and cannot give the step its services"},
		"this one":         {[]string{"Launchway-Station-Runs", "services,resources"}, `"services":[{"name":"db","image":"registry.example/postgres:17","env":[]`},
	} {
		t.Run(name, func(t *testing.T) {
			f := startFlights(t)
			st, pool := f.joined(f.r, "acme")
			f.makePipeline(pool)
			f.start(developer, "start-plan-1", ``)
			_, claimed := st.claim(f.r, "?wait=0")
			result := map[string]any{"fence": claimed[0].Fence, "outcome": "succeeded", "code": "read", "commit": strings.Repeat("ab", 20), "ref_kind": "branch",
				"definition": "defaults: {image: 'registry.example/tool:1'}\ncheckout: false\ncontainers: {db: {image: 'registry.example/postgres:17', service: true}}\nsteps:\n  build: {run: make}\n"}
			base := "/v1/organizations/acme/flight-work/"
			f.readPlanWork(st, base+claimed[0].Item.String(), claimed[0].Fence)
			if status, body := st.do(f.r, "PUT", base+claimed[0].Item.String()+"/plan-result", result); status != 200 {
				t.Fatalf("the plan result: %d %s", status, body)
			}
			_, claimed = st.claim(f.r, "?wait=0")
			if len(claimed) != 1 {
				t.Fatalf("claimed %+v", claimed)
			}
			status, body := st.do(f.r, "PUT", base+claimed[0].Item.String()+"/step", map[string]int64{"fence": claimed[0].Fence}, c.headers...)
			if status != 200 || !strings.Contains(string(body), c.want) || strings.Contains(string(body), `"services"`) != (c.headers != nil) {
				t.Errorf("%d %s", status, body)
			}
			f.r.stop()
			<-f.r.done
		})
	}
}
