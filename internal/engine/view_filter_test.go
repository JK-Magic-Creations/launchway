package engine

import (
	"fmt"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The dashboard's viewing is part of the query: with a couple of thousand runs of fifty Repositories, a list for one
// person's Repositories and their own Flights is the same few queries as with ten, and holds exactly the right rows.
func TestViewingIsAppliedInsideTheQuery(t *testing.T) {
	addr := testdb.New(t)
	e := open(t, addr, &clock{t: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)})
	t.Cleanup(func() { e.Close() })
	if e.db.pg {
		t.Skip("the query counter wraps SQLite")
	}
	const repos, per = 50, 40
	wantMine, wantTeam := 0, 0
	for r := 0; r < repos; r++ {
		for i := 0; i < per; i++ {
			actor := fmt.Sprintf("person%d", i%4)
			if _, err := e.CreateRun(NewRun{Project: fmt.Sprintf("repo%02d", r), Pipeline: parse(t, fanIn), Trigger: Trigger{Event: "push", Branch: "main", Actor: actor},
				Source: Source{Kind: "dir", Path: "/tmp"}}); err != nil {
				t.Fatal(err)
			}
			if r < 10 {
				wantTeam++
				if actor == "person1" {
					wantMine++
				}
			}
		}
	}
	team := make([]string, 10)
	for i := range team {
		team[i] = fmt.Sprintf("repo%02d", i)
	}
	cond, args := store.WhereMadeBy("actor", "author", "person1", nil)
	f, _ := faultify(t, e.db, addr)
	mine, err := e.ListRuns(RunFilter{OnlyProjects: team, Cond: cond, CondArgs: args, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	all, err := e.ListRuns(RunFilter{OnlyProjects: team, Limit: 500})
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != wantMine || len(all) != min(wantTeam, 500) {
		t.Fatalf("mine %d (want %d), team %d (want %d)", len(mine), wantMine, len(all), min(wantTeam, 500))
	}
	for _, r := range mine {
		if r.Actor != "person1" {
			t.Fatalf("a run of %s in Mine", r.Actor)
		}
	}
	// The number of queries does not grow with the rows: a list of five and a list of five hundred cost the same.
	count := func(limit int) int {
		b := f.ops["query"]
		if _, err := e.ListRuns(RunFilter{OnlyProjects: team, Cond: cond, CondArgs: args, Limit: limit}); err != nil {
			t.Fatal(err)
		}
		return f.ops["query"] - b
	}
	if few, many := count(5), count(500); few != many || many > 12 {
		t.Fatalf("5 rows cost %d queries and 500 rows %d", few, many)
	}
}

// The latest Flight of EACH pipeline: a newer Flight of another pipeline does not hide it, and a tie in time is broken the same way every time.
func TestLatestFlightOfEachPipeline(t *testing.T) {
	e, clk := newEngine(t)
	mk := func(file string) string {
		r, err := e.CreateRun(NewRun{Project: "shop", PipelineFile: file, Pipeline: parse(t, fanIn), Trigger: Trigger{Event: "push", Branch: "main", Actor: "ann"}, Source: Source{Kind: "dir", Path: "/tmp"}})
		if err != nil {
			t.Fatal(err)
		}
		return r.ID
	}
	a1 := mk("ci")
	clk.Add(time.Minute)
	b1 := mk("deploy") // newer than ci's, and a different pipeline
	a2 := mk("ci")     // the same instant as b1: the greater id wins within a pipeline
	got, err := e.ListRuns(RunFilter{Cond: store.WhereLatestPerPipeline(), Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, r := range got {
		ids[r.ID] = true
	}
	if len(got) != 2 || !ids[b1] || ids[a1] || !ids[a2] {
		t.Fatalf("got %v (a1 %s, b1 %s, a2 %s)", ids, a1, b1, a2)
	}
	only, err := e.ListRuns(RunFilter{Cond: store.WhereLatestPerPipeline(), PipelineFile: "ci", Limit: 50})
	if err != nil || len(only) != 1 || only[0].ID != a2 {
		t.Fatalf("the latest of ci: %v %v", only, err)
	}
}
