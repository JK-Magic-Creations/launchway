package engine

import (
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A run made for a pipeline file keeps the file's key and shows it in its summary; a run made without one, and a row
// from before schema 69, show the empty key, which is the default file. A build that knows only schema 68 still
// creates runs against the database and leaves the column out, so those read as the default file too.
func TestRunKeepsItsPipelineFile(t *testing.T) {
	clk, addr := newClock(), testdb.Empty(t)
	old := mustOpenAs(t, addr, clk, schemaWorkExtras, &syncBuffer{})
	before := create(t, old, linear, Trigger{Event: "manual"})
	old.Close()

	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	defer cur.Close()
	r, err := cur.CreateRun(cur.LiveScope(), NewRun{Project: "demo", Pipeline: parse(t, linear), Trigger: Trigger{Event: "manual"}, Source: Source{Kind: "dir", Path: "/tmp"}, PipelineFile: "release"})
	if err != nil {
		t.Fatal(err)
	}
	if r.PipelineFile != "release" {
		t.Fatalf("the created run is of %q, want release", r.PipelineFile)
	}
	plain := create(t, cur, linear, Trigger{Event: "manual"})
	for id, want := range map[string]string{r.ID: "release", before: "", plain: ""} {
		d, err := cur.GetRun(id)
		if err != nil {
			t.Fatal(err)
		}
		if d.PipelineFile != want {
			t.Errorf("run %s is of %q, want %q", id, d.PipelineFile, want)
		}
		var col string
		if err := cur.db.QueryRow(`SELECT pipeline_file FROM runs WHERE id = ?`, id).Scan(&col); err != nil || col != want {
			t.Errorf("run %s stores %q (%v), want %q", id, col, err, want)
		}
	}
}
