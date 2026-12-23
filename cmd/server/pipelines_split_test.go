package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
)

const splitDefinition = `defaults: {image: 'registry.example/tool:1'}
steps:
  test: {split: 3, list: list, run: "xargs run-tests", reports: {tests: tests.json}}
  report: {run: report, needs: test}
`

// divided is a Station's containers for a step that is divided: list prints the packages, and the tests of each package a part gets take a second,
// but for the slow one.
type divided struct {
	walkSteps
	packages []string
	mu       sync.Mutex
	parts    [][]string
}

func (e *divided) Run(_ context.Context, stdout, _ io.Writer, s agent.Step) (agent.Outcome, error) {
	switch commands := strings.Join(s.Commands, "\n"); {
	case commands == "list":
		_, err := io.WriteString(stdout, strings.Join(e.packages, "\n")+"\n")
		return agent.Outcome{}, err
	case strings.HasSuffix(commands, "xargs run-tests"):
		return agent.Outcome{}, e.test(s)
	}
	return agent.Outcome{}, nil
}

// test reads the packages of the part where the step is told they are, and writes what a test tool would.
func (e *divided) test(s agent.Step) error {
	at := slices.IndexFunc(s.Env, func(v string) bool { return strings.HasPrefix(v, "LAUNCHWAY_PART_FILE=/workspace/") })
	if at < 0 {
		return errors.New("the step is not told where its items are")
	}
	raw, err := os.ReadFile(filepath.Join(s.Workspace, strings.TrimPrefix(s.Env[at], "LAUNCHWAY_PART_FILE=/workspace/")))
	if err != nil {
		return err
	}
	items := strings.Fields(string(raw))
	e.mu.Lock()
	e.parts = append(e.parts, items)
	e.mu.Unlock()
	var out strings.Builder
	for _, p := range items {
		took := 1
		if strings.HasSuffix(p, "slow") {
			took = 60
		}
		fmt.Fprintf(&out, `{"Action":"pass","Package":%q,"Test":"TestIt","Elapsed":%d}`+"\n"+`{"Action":"pass","Package":%q,"Elapsed":%d}`+"\n", p, took, p, took)
	}
	return os.WriteFile(filepath.Join(s.Workspace, "tests.json"), []byte(out.String()), 0o600)
}

// took are the packages each part got since the last call, those of a part together, in order.
func (e *divided) took() (parts []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, p := range e.parts {
		parts = append(parts, strings.Join(p, " "))
	}
	slices.Sort(parts)
	e.parts = nil
	return parts
}

// divided runs the pipeline and gives its divided step, which was dealt as said, and the Flight.
func (p *walk) divided(dealtBy string) (split map[string]any, id string) {
	p.t.Helper()
	status, started := p.w.callAs(p.t, p.w.owner.Text, "POST", paymentsFlights, "", "start-by-"+dealtBy)
	if status != 201 {
		p.t.Fatalf("start a Flight: %d %v", status, started)
	}
	id = textOf(p.t, started, "id")
	if got := p.until(id, "the Flight to end", over); got["status"] != "succeeded" {
		p.t.Fatalf("the Flight: %v; %v", got, p.steps(id))
	}
	status, got := p.page("GET", "/flights/"+id+"/splits", nil)
	raw, err := json.Marshal(got["items"])
	var splits []map[string]any
	if err = errors.Join(err, json.Unmarshal(raw, &splits)); err != nil || status != 200 || len(splits) != 1 {
		p.t.Fatalf("the divided steps: %d %v, %v", status, got, err)
	}
	s := splits[0]
	if said := fmt.Sprint(s["step"], s["status"], s["items"], s["dealt_by"]); said != fmt.Sprint("test", "succeeded", float64(5), dealtBy) || s["slowest_part"] == nil {
		p.t.Errorf("the divided step: %v", s)
	}
	return s, id
}

// itemsOfParts is what each part of the step test had to do, in one text.
func (p *walk) itemsOfParts(id string, parts int) (held string) {
	p.t.Helper()
	for part := range parts {
		status, got := p.page("GET", fmt.Sprintf("/flights/%s/splits/test/%d/items", id, part+1), nil)
		if untrusted, ok := got["untrusted"].(bool); status != 200 || !ok || !untrusted {
			p.t.Errorf("the items of part %d: %d %v", part+1, status, got)
		}
		held += fmt.Sprint(got["items"])
	}
	return held
}

// A step divided into three parts runs on two Stations that never speak to each other: every item runs once, the first time dealt by name, and the
// next time by how long each took, so that the slow one has a part of its own. The run says which part was the slowest and what it held.
func TestADividedStepRunsOnTwoStationsAndLearnsFromItsTimes(t *testing.T) {
	w := newCloneWorldOn(t, newSetup(t), "-station-renew-every", "1s")
	w.repository(t, "payments", "private")
	w.pushes(t)(".launchway/pipeline.yaml", splitDefinition, "pipeline")
	status, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/payments", "", "")
	if status != 200 {
		t.Fatalf("the repository: %d %v", status, repo)
	}
	first, pool := w.station(t, "")
	second, _ := w.station(t, pool)
	w.register(t, textOf(t, repo, "id"))
	steps := &divided{packages: []string{"p/a", "p/b", "p/c", "p/d", "p/slow"}}
	walkStation(t, w, first, steps, 1)
	walkStation(t, w, second, steps, 1)
	p := &walk{t: t, w: w}
	split, _ := p.divided("name")
	if tests, ok := split["tests"].(map[string]any); !ok || tests["total"] != float64(5) || tests["passed"] != float64(5) {
		t.Errorf("the tests of all parts: %v", split["tests"])
	}
	if all := strings.Fields(strings.Join(steps.took(), " ")); len(all) != 5 || len(slices.Compact(slices.Sorted(slices.Values(all)))) != 5 {
		t.Errorf("the parts ran %v, want each package once", all)
	}
	split, id := p.divided("time")
	if parts := steps.took(); len(parts) != 3 || parts[2] != "p/slow" || split["expected_ms"] != float64(60000) {
		t.Errorf("the parts of the second run: %q, expected %v", parts, split["expected_ms"])
	}
	held := p.itemsOfParts(id, 3)
	if strings.Count(held, "item:") != 5 || !strings.Contains(held, "item:p/slow usual_ms:60000") {
		t.Errorf("what the parts held: %s", held)
	}
}

// A Station holds a list to what the server takes, so that a list one of them refuses is never sent to the other.
func TestTheStationAndTheServerHoldAListToTheSameBounds(t *testing.T) {
	for what, bound := range map[string][2]int{
		"items": {flight.MaxItems, pipelines.MaxSplitItems}, "bytes of an item": {flight.MaxItemBytes, pipelines.MaxItemBytes}, "bytes": {agent.MaxList, pipelines.MaxSplitBytes},
	} {
		if bound[0] != bound[1] {
			t.Errorf("the most %s: the Station holds a list to %d, the server to %d", what, bound[0], bound[1])
		}
	}
}
