package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A variable of the Project a pipeline lives in reaches the run over the Organization's value of the same name: the input that
// names it has the Project's value, and the step reads it.
func TestAProjectsVariableReachesTheRunsOfItsPipelines(t *testing.T) {
	f := startFlights(t)
	st, pool := f.joined(f.r, "acme")
	const org = "/v1/organizations/acme"
	send := func(want int, method, path, body string, headers ...string) string {
		t.Helper()
		status, text, _ := f.r.call(method, path, alice, body, headers...)
		if status != want {
			t.Fatalf("%s %s: %d %s, want %d", method, path, status, text, want)
		}
		return text
	}
	var project struct{ ID string }
	if err := json.Unmarshal([]byte(send(201, "POST", org+"/projects", `{"name":"pay"}`, "Idempotency-Key", "make-project-key")), &project); err != nil {
		t.Fatal(err)
	}
	send(201, "POST", pipelinesPath, `{"name":"payments","repository_url":"https://git.example.com/acme/payments.git","project":"`+project.ID+`","pool_id":"`+pool.String()+`"}`,
		"Idempotency-Key", "make-placed-pipeline-key")
	send(200, "PUT", org+"/variables/region", `{"type":"string","value":"eu"}`)
	send(200, "PUT", org+"/projects/"+project.ID+"/variables/region", `{"type":"string","value":"us"}`)
	_, text := f.start(alice, "start-inputs-1", ``)
	started := f.decode(text)
	status, claimed := st.claim(f.r, "?wait=0")
	if status != 200 || len(claimed) != 1 {
		t.Fatalf("claim: %d %+v", status, claimed)
	}
	base := org + "/flight-work/" + claimed[0].Item.String()
	src := "defaults: {image: 'registry.example/tool:1'}\ninputs:\n  region: {from: region, default: none}\nsteps:\n  build: {run: make}\n"
	if status, body := st.do(f.r, "PUT", base+"/plan-result", map[string]any{"fence": claimed[0].Fence, "outcome": "succeeded", "code": "read",
		"commit": strings.Repeat("ef", 20), "ref_kind": "branch", "definition": src}); status != 200 {
		t.Fatalf("plan: %d %s", status, body)
	}
	flight := strings.ReplaceAll(send(200, "GET", org+"/flights/"+started.ID, ""), " ", "")
	if !strings.Contains(flight, `"value":"us"`) || !strings.Contains(flight, `"source":"variable"`) {
		t.Errorf("the Flight's inputs: %s", flight)
	}
	f.r.stop()
	<-f.r.done
}

// The name of an input is held to the pipeline file's pattern before anything is kept: one no file can declare is refused, a NUL
// byte included, which the database would not take.
func TestAnInputNameNoFileCanDeclareIsRefused(t *testing.T) {
	f := startFlights(t)
	_, pool := f.joined(f.r, "acme")
	f.makePipeline(pool)
	for i, name := range []string{`a\u0000b`, `a b`, `1x`} {
		status, text := f.start(developer, "start-bad-input-"+string(rune('a'+i)), `{"inputs":[{"name":"`+name+`","value":"x"}]}`)
		if status < 400 || status >= 500 {
			t.Errorf("%s: %d %s", name, status, text)
		}
	}
	f.r.stop()
	<-f.r.done
}
