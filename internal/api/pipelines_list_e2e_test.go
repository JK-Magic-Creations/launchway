package api

import (
	"bufio"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// The pipelines summary: one row for each pipeline file with its newest Flight, in pages after a cursor.
func TestPipelineSummaryPages(t *testing.T) {
	e := setup(t, 5*time.Second)
	e.runner(t, "r1")
	a := e.start(t, "pipeline: one\nsteps:\n  a:\n    image: none\n    run: echo hello-from-a\n")
	b := e.start(t, "pipeline: two\nsteps:\n  b:\n    image: none\n    run: echo hello-from-b\n")
	e.waitFor(t, a, "the first run", func(d *engine.RunDetail) bool { return d.Status == engine.RunSucceeded })
	e.waitFor(t, b, "the second run", func(d *engine.RunDetail) bool { return d.Status == engine.RunSucceeded })

	var page struct {
		Pipelines []struct {
			Project      string             `json:"project"`
			PipelineFile string             `json:"pipeline_file"`
			Latest       *engine.RunSummary `json:"latest"`
		} `json:"pipelines"`
		NextCursor string `json:"next_cursor"`
	}
	getJSON(t, e.srv.URL+"/api/v1/pipelines?limit=200", &page)
	if len(page.Pipelines) == 0 || page.Pipelines[0].Latest == nil || len(page.Pipelines[0].Latest.Steps) == 0 {
		t.Fatalf("one row for the default pipeline with its newest Flight and its steps, got %+v", page)
	}
	if page.Pipelines[0].Latest.ID != b {
		t.Fatalf("the newest Flight of the pipeline is %s, got %s", b, page.Pipelines[0].Latest.ID)
	}
	var one struct {
		Pipelines []any `json:"pipelines"`
	}
	getJSON(t, e.srv.URL+"/api/v1/pipelines?limit=1", &one)
	if len(one.Pipelines) > 1 {
		t.Fatalf("a page holds at most limit rows: %d", len(one.Pipelines))
	}
	var none struct {
		Pipelines []any `json:"pipelines"`
	}
	getJSON(t, e.srv.URL+"/api/v1/pipelines?repository=nobody-reads-this", &none)
	if len(none.Pipelines) != 0 {
		t.Fatalf("an unknown Repository has no pipelines: %+v", none)
	}
	if code, _ := post(t, e.srv.URL+"/api/v1/pipelines?cursor=%21", ""); code == http.StatusOK {
		t.Fatal("a cursor the server did not give is refused")
	}
}

// Searching a Flight's logs streams the matching lines, step by step, and ends with a summary.
func TestSearchRunLogs(t *testing.T) {
	e := setup(t, 5*time.Second)
	e.runner(t, "r1")
	id := e.start(t, "pipeline: demo\nsteps:\n  a:\n    image: none\n    run: |\n      echo first line\n      echo NEEDLE found here\n  b:\n    image: none\n    needs: a\n    run: echo another needle\n")
	e.waitFor(t, id, "the run", func(d *engine.RunDetail) bool { return d.Status == engine.RunSucceeded })
	resp, err := http.Get(e.srv.URL + "/api/v1/runs/" + id + "/log-search?q=needle")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/x-ndjson") {
		t.Fatalf("content type %q", ct)
	}
	var hits []LogHit
	var done map[string]any
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if m["done"] == true {
			done = m
			continue
		}
		var h LogHit
		_ = json.Unmarshal(sc.Bytes(), &h)
		hits = append(hits, h)
	}
	if len(hits) != 2 || hits[0].Step != "a" || hits[1].Step != "b" || done == nil || done["truncated"] != false {
		t.Fatalf("hits %+v, done %v", hits, done)
	}
	if r, _ := http.Get(e.srv.URL + "/api/v1/runs/" + id + "/log-search"); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("a search with no text is refused, got %d", r.StatusCode)
	}
}
