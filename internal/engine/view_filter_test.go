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
	// The counter below counts every statement the database sees in a window, so the engine's own periodic reads (the reaper's
	// ticks and its per-minute sweeps) must not be running: they would be counted as the cost of the call under test, and more
	// of them fit in a window when the machine is slow. The loops are stopped; the call under test is made directly.
	e.cancelBg()
	e.bg.Wait()
	const repos, per = 50, 40
	wantMine, wantTeam := 0, 0
	for r := 0; r < repos; r++ {
		for i := 0; i < per; i++ {
			actor := fmt.Sprintf("person%d", i%4)
			if _, err := e.CreateRun(e.LiveScope(), NewRun{Project: fmt.Sprintf("repo%02d", r), Pipeline: parse(t, fanIn), Trigger: Trigger{Event: "push", Branch: "main", Actor: actor},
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
		b := f.count("query")
		if _, err := e.ListRuns(RunFilter{OnlyProjects: team, Cond: cond, CondArgs: args, Limit: limit}); err != nil {
			t.Fatal(err)
		}
		return f.count("query") - b
	}
	if few, many := count(5), count(500); few != many || many > 12 {
		t.Fatalf("5 rows cost %d queries and 500 rows %d", few, many)
	}
}

// The latest Flight of EACH pipeline: a newer Flight of another pipeline does not hide it, and a tie in time is broken the same way every time.
func TestLatestFlightOfEachPipeline(t *testing.T) {
	e, clk := newEngine(t)
	mk := func(file string) string {
		r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "shop", PipelineFile: file, Pipeline: parse(t, fanIn), Trigger: Trigger{Event: "push", Branch: "main", Actor: "ann"}, Source: Source{Kind: "dir", Path: "/tmp"}})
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

// WhereIn at every length that matters (empty, one, the edges of a chunk and of the array form, tens of thousands): the right
// rows and no others, and an empty list matches nothing, on SQLite and on PostgreSQL.
func TestWhereInAtEveryLength(t *testing.T) {
	e, _ := newEngine(t)
	for _, p := range []string{"repo-a", "repo-b", "repo-c"} {
		if _, err := e.CreateRun(e.LiveScope(), NewRun{Project: p, Pipeline: parse(t, fanIn), Trigger: Trigger{Event: "push", Branch: "main", Actor: "ann"}, Source: Source{Kind: "dir", Path: "/tmp"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []int{0, 1, 500, 501, 1000, 1001, 40000, 70000} {
		names := make([]string, n)
		for i := range names {
			names[i] = fmt.Sprintf("filler-%06d", i)
		}
		want := 0
		if n >= 1 {
			names[n/2], want = "repo-a", 1
		}
		if n >= 2 {
			names[n-1], want = "repo-b", 2
		}
		cond, args := store.WhereIn("project", names)
		got, err := e.ListRuns(RunFilter{Cond: cond, CondArgs: args, Limit: 50})
		if err != nil {
			t.Fatalf("%d names: %v", n, err)
		}
		if len(got) != want {
			t.Fatalf("%d names: %d runs, want %d", n, len(got), want)
		}
		for _, r := range got {
			if r.Project != "repo-a" && r.Project != "repo-b" {
				t.Fatalf("%d names: a run of %s", n, r.Project)
			}
		}
		if n > 1000 && len(args) != 1 {
			t.Fatalf("%d names bound as %d values, want one array", n, len(args))
		}
		within, err := e.LaunchRepositories("", "", names)
		if err != nil || len(within) != 0 {
			t.Fatalf("%d names: Launch repositories %v %v", n, within, err)
		}
	}
}
