package engine

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A change that several pipelines act on is claimed once for each pipeline, and then for the ref: a claim tried again
// is refused for every pipeline already claimed, and the ref moves once.
func TestPushIsClaimedOncePerPipeline(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	defer e.Close()
	if err := e.SeedRefs("demo", map[string]string{"refs/heads/main": "aaa"}, 1); err != nil {
		t.Fatal(err)
	}
	change := RefChange{Ref: "refs/heads/main", Old: "aaa", New: "bbb", SeenAt: 2, Spread: true}
	for try := 0; try < 2; try++ {
		for _, key := range []string{"release", "nightly"} {
			c := change
			c.Pipeline, c.More = key, true
			claimed, err := e.RecordPush("demo", c, PushDecision{Ref: c.Ref, SHA: "bbb", Outcome: "ignored"})
			if err != nil || claimed != (try == 0) {
				t.Fatalf("try %d, pipeline %s: claimed %v, %v", try, key, claimed, err)
			}
		}
		claimed, err := e.RecordPush("demo", change, PushDecision{Ref: change.Ref, SHA: "bbb", Outcome: "ignored"})
		if err != nil || claimed != (try == 0) {
			t.Fatalf("try %d, the ref: claimed %v, %v", try, claimed, err)
		}
	}
	// A later push of the ref forgets the claims of the earlier commit.
	next := RefChange{Ref: change.Ref, Old: "bbb", New: "ccc", SeenAt: 3, Spread: true}
	if ok, err := e.RecordPush("demo", next, PushDecision{Ref: next.Ref, SHA: "ccc", Outcome: "ignored"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM push_pipelines`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d claims are left, %v", n, err)
	}
}

// A server whose view is behind (it still sees the ref at an older commit) claims nothing for the pipelines of a change
// the ref has moved past: the claims were deleted when the ref moved, and the ref's row refuses them.
func TestLaggingServerStartsNothing(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	defer e.Close()
	if err := e.SeedRefs("demo", map[string]string{"refs/heads/main": "www"}, 1); err != nil {
		t.Fatal(err)
	}
	move := func(old, new string, seen int64, key string, more bool) bool {
		ok, err := e.RecordPush("demo", RefChange{Ref: "refs/heads/main", Old: old, New: new, SeenAt: seen, Spread: true, Pipeline: key, More: more},
			PushDecision{Ref: "refs/heads/main", SHA: new, Outcome: "ignored"})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	// This server moves the ref from www to xxx, then to yyy.
	if !move("www", "xxx", 2, "a", true) || !move("www", "xxx", 2, "", false) || !move("xxx", "yyy", 3, "a", true) || !move("xxx", "yyy", 3, "", false) {
		t.Fatal("the claims of the servers that are up to date were refused")
	}
	// A lagging one still sees www to xxx.
	if move("www", "xxx", 2, "a", true) || move("www", "xxx", 2, "b", true) || move("www", "xxx", 2, "", false) {
		t.Fatal("a server that is behind claimed a change the ref has moved past")
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM push_pipelines`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d claims are left, %v", n, err)
	}
}

// A run of one pipeline does not supersede a sibling pipeline's run of the same ref; a newer run of the same
// pipeline does.
func TestSupersedeKeepsSiblingPipelines(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	defer e.Close()
	start := func(file string) *RunSummary {
		r, err := e.CreateRun(NewRun{Project: "demo", Pipeline: parse(t, "supersede: true\n"+linear), Trigger: Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main", SHA: "abc"},
			Source: Source{Kind: "dir", Path: "/tmp"}, PipelineFile: file})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a, b, c := start("a"), start("b"), start("c")
	for _, r := range []*RunSummary{a, b, c} {
		if d, _ := e.GetRun(r.ID); d.CancelRequested {
			t.Fatalf("the run of pipeline %q was cancelled by a sibling", r.PipelineFile)
		}
	}
	a2 := start("a")
	if d, _ := e.GetRun(a.ID); !d.CancelRequested {
		t.Fatal("a newer run of the same pipeline did not supersede the older one")
	}
	for _, r := range []*RunSummary{b, c, a2} {
		if d, _ := e.GetRun(r.ID); d.CancelRequested {
			t.Fatalf("the run of pipeline %q was cancelled", r.PipelineFile)
		}
	}
}

// A push is claimed for each pipeline only when this build knows schema 70 and, on PostgreSQL, no server that does
// not know it is connected.
func TestPipelinePushesNeedEveryServer(t *testing.T) {
	addr := testdb.New(t)
	old := mustOpenAs(t, addr, newClock(), schemaPipelineFiles, &syncBuffer{})
	if old.PipelinePushes() {
		t.Fatal("a build that does not know schema 70 fans out")
	}
	old.Close()
	e := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
	defer e.Close()
	if !e.PipelinePushes() {
		t.Fatal("SQLite has one server, and it knows schema 70")
	}
	e.db.pg = true // only for the question: nothing is asked of the database
	defer func() { e.db.pg = false }()
	if e.PipelinePushes() {
		t.Fatal("before the reaper has looked for older servers it fans out")
	}
	olderSeen.Store(e, olderCheck{at: time.Now(), pre70: true})
	if e.PipelinePushes() {
		t.Fatal("it fans out while a server of an older release is connected")
	}
	olderSeen.Store(e, olderCheck{at: time.Now()})
	if !e.PipelinePushes() {
		t.Fatal("it does not fan out when every server knows schema 70")
	}
}
