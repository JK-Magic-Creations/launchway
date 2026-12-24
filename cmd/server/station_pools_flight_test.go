//go:build runtime

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	stepcontainer "github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

const twoPoolsDefinition = `defaults: {image: 'docker.io/library/alpine:3.25'}
steps:
  - name: office
    run: 'echo "ran office"; cat hello.txt; echo "made in the office" > note.txt'
    outputs: { note: { type: file, path: note.txt } }
  - name: cloud
    run: 'echo "ran cloud"; cat hello.txt note.txt'
    needs: office
    station: { pool: cloud, labels: [arm] }
`

// startStationOf runs a real Station with a work directory of its own until the test ends, and returns its executor, which says what its steps wrote.
func startStationOf(t *testing.T, f flightsWorld, st *stationProgram, origin, gitProgram string) *heardExecutor {
	t.Helper()
	dir := t.TempDir()
	gc, err := git.New(t.Context(), git.Config{Runner: localOrigin{path: origin}, Program: gitProgram, Scratch: filepath.Join(dir, "git"), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	rt, sock := realRuntime(t)
	containers, err := stepcontainer.New(stepcontainer.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	ex := &heardExecutor{Executor: containers}
	logs := filepath.Join(dir, "logs")
	if err = os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Config{Server: &programServer{Client: st.cl}, Client: st.cl, Clock: f.clk, Slots: 1, Grace: 5 * time.Second, Log: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc})
	a.Register("pipelines.step", flight.NewStepHandler(ex, gc, nil, filepath.Join(dir, "work"), logs))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if rerr := <-done; rerr != nil {
			t.Errorf("a Station ended with %v", rerr)
		}
	})
	return ex
}

// Two real Stations in two pools: the first step of a pipeline runs on the Station of the pipeline's pool and the second on the one of the
// other pool that has the label it asks for, with the file the first one handed on.
func TestTwoStationsInTwoPoolsRunOnePipelineOnTheRealServer(t *testing.T) {
	f := startFlights(t)
	office, officeCode := f.pool(f.r, "acme", "builders", 1)
	cloud, _ := f.pool(f.r, "acme", "cloud", 1)
	status, body := f.asAlice(f.r, "POST", "/v1/organizations/acme/station-pools/"+cloud.String()+"/join-codes", map[string]any{"labels": []string{"arm"}, "uses": 1})
	var code struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &code); status != 201 || err != nil {
		t.Fatalf("the code of the cloud pool: %d %s", status, body)
	}
	first := joinProgram(t, f.stationWorld, f.r, "acme", officeCode)
	second := joinProgram(t, f.stationWorld, f.r, "acme", code.Code)
	f.makePipeline(office)

	_, made, _ := f.r.call("GET", pipelinesPath+"/payments", developer, "")
	var pipeline struct {
		ID             uuid.UUID `json:"id"`
		RepositoryURL  string    `json:"repository_url"`
		DefinitionPath string    `json:"definition_path"`
		DefaultBranch  string    `json:"default_branch"`
	}
	if err := json.Unmarshal([]byte(made), &pipeline); err != nil {
		t.Fatalf("the pipeline: %v: %s", err, made)
	}
	scope := f.scopes["acme"]
	if err := wall.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.parts[0].access.SetPoolServes(ctx, tx, scope, cloud, access.PoolServes{Pipelines: []access.PoolPipeline{{ID: pipeline.ID, RepositoryURL: pipeline.RepositoryURL, DefinitionPath: pipeline.DefinitionPath, DefaultBranch: pipeline.DefaultBranch}}})
		return err
	}); err != nil {
		t.Fatal(err)
	}

	gitProgram, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	origin := makeOrigin(t, gitProgram, twoPoolsDefinition)
	onOffice := startStationOf(t, f, first, origin, gitProgram)
	onCloud := startStationOf(t, f, second, origin, gitProgram)

	status, text := f.start(developer, "start-pools-1", ``)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	id := f.decode(text).ID
	eventually(t, "the second step to write", func() bool { return onCloud.hears("hello from the commit") })
	var last string
	for range 40 {
		_, last, _ = f.r.call("GET", "/v1/organizations/acme/flights/"+id, viewer, "")
		if strings.Contains(last, `"succeeded"`) || strings.Contains(last, `"failed"`) {
			break
		}
		if err = wait.For(t.Context(), "the Flight to be recorded", 250*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	_, steps, _ := f.r.call("GET", "/v1/organizations/acme/flights/"+id+"/steps", viewer, "")
	if !strings.Contains(last, `"succeeded"`) {
		t.Fatalf("the Flight: %s\nthe steps: %s", last, steps)
	}
	var list struct {
		Items []struct {
			Step    string `json:"step"`
			Pool    string `json:"pool"`
			Station string `json:"station_id"`
		} `json:"items"`
	}
	if err = json.Unmarshal([]byte(steps), &list); err != nil {
		t.Fatal(err)
	}
	pools, stationsOf := map[string]string{}, map[string]string{}
	for _, s := range list.Items {
		pools[s.Step], stationsOf[s.Step] = s.Pool, s.Station
	}
	t.Logf("where the steps ran: pools %v, Stations %v", pools, stationsOf)
	if pools["office"] != "builders" || pools["cloud"] != "cloud" || stationsOf["office"] == stationsOf["cloud"] {
		t.Errorf("the steps: %s", steps)
	}
	if a, b := strings.Join(onOffice.heard(), ""), strings.Join(onCloud.heard(), ""); !strings.Contains(a, "ran office") || strings.Contains(a, "ran cloud") || !strings.Contains(b, "ran cloud") || !strings.Contains(b, "made in the office") || strings.Contains(b, "ran office") {
		t.Errorf("the steps of the first Station wrote %q and of the second %q", a, b)
	}
	if a, b := f.stepLog(id, "office"), f.stepLog(id, "cloud"); !strings.Contains(a, "ran office") || !strings.Contains(b, "ran cloud") || !strings.Contains(b, "made in the office") {
		t.Errorf("the server's log of the first step is %q and of the second %q", a, b)
	}
}
