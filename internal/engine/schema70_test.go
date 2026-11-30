package engine

import (
	"context"
	"database/sql"
	"net/url"
	"slices"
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
		r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "demo", Pipeline: parse(t, "supersede: true\n"+linear), Trigger: Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main", SHA: "abc"},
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
	addr := testdb.Empty(t)
	old := mustOpenAs(t, addr, newClock(), schemaPipelineFiles, &syncBuffer{})
	if old.PipelinePushes() {
		t.Fatal("a build that does not know schema 70 fans out")
	}
	old.Close()
	e := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
	defer e.Close()
	pg := e.db.pg
	if !pg && !e.PipelinePushes() {
		t.Fatal("SQLite has one server, and it knows schema 70")
	}
	e.db.pg = true // only for the question: nothing is asked of the database
	defer func() { e.db.pg = pg }()
	olderSeen.Delete(e)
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

// A pipeline of a change to a ref that is new is claimed by inserting its claim first and looking for the ref's row
// after, so a ref that was claimed before the look is seen: the claim is refused and nothing is left behind.
func TestNewRefClaimLooksAfterInserting(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	defer e.Close()
	change := RefChange{Ref: "refs/tags/v1", New: "aaa", SeenAt: 2, Spread: true, Pipeline: "a", More: true}
	// Another server claimed the whole change a moment ago: the ref has a row.
	last := change
	last.Pipeline, last.More = "", false
	if ok, err := e.RecordPush("demo", last, PushDecision{Ref: last.Ref, SHA: "aaa", Outcome: "ignored"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := e.RecordPush("demo", change, PushDecision{Ref: change.Ref, SHA: "aaa", Outcome: "ignored"}); err != nil || ok {
		t.Fatalf("a pipeline of a settled new ref was claimed: %v %v", ok, err)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM push_pipelines`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d claims are left, %v", n, err)
	}
	// The order itself: the claim is recorded before the ref is looked for.
	tx, err := e.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	other := change
	other.Ref = "refs/tags/v2"
	if ok, err := claimPipeline(tx, "demo", other); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := tx.QueryRow(`SELECT COUNT(*) FROM push_pipelines WHERE ref = ?`, other.Ref).Scan(&n); err != nil || n != 1 {
		t.Fatalf("the claim is not in the transaction: %d, %v", n, err)
	}
}

// A server in several-pipelines mode that claimed the default pipeline of a push on its own leaves a server that
// claims the whole push in one step unable to start the default again.
func TestMixedModeDoesNotStartTheDefaultTwice(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	defer e.Close()
	if err := e.SeedRefs("demo", map[string]string{"refs/heads/main": "aaa"}, 1); err != nil {
		t.Fatal(err)
	}
	fan := RefChange{Ref: "refs/heads/main", Old: "aaa", New: "bbb", SeenAt: 2, Spread: true, More: true}
	if ok, err := e.RecordPush("demo", fan, PushDecision{Ref: fan.Ref, SHA: "bbb", Outcome: "ignored"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	whole := RefChange{Ref: fan.Ref, Old: "aaa", New: "bbb", SeenAt: 2}
	if ok, err := e.RecordPush("demo", whole, PushDecision{Ref: whole.Ref, SHA: "bbb", Outcome: "ignored"}); err != nil || ok {
		t.Fatalf("the whole push was claimed after its default pipeline was: %v %v", ok, err)
	}
	// Alone, the whole push is claimed, and leaves no claim behind.
	other := RefChange{Ref: fan.Ref, Old: "aaa", New: "ccc", SeenAt: 3}
	if ok, err := e.RecordPush("demo", other, PushDecision{Ref: other.Ref, SHA: "ccc", Outcome: "ignored"}); err != nil || !ok {
		t.Fatal(ok, err)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM push_pipelines`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d claims are left, %v", n, err)
	}
}

// On PostgreSQL, the connections of the role that keep several pipelines off are those with no name, the base name,
// an older schema, or a name that is not a well-known tool; tools and servers of schema 70 or newer do not.
func TestWhichConnectionsKeepSeveralPipelinesOff(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("PostgreSQL only")
	}
	addr := testdb.New(t)
	e := mustOpenAs(t, addr, newClock(), 0, &syncBuffer{})
	defer e.Close()
	open := func(name string) {
		u, _ := url.Parse(addr)
		q := u.Query()
		q.Set("application_name", name)
		u.RawQuery = q.Encode()
		db, err := sql.Open("pgx", u.String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if err := db.Ping(); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"psql", "pg_dump", "launchway-test", "launchway-s70", "launchway-s99"} {
		open(name)
	}
	// Connections of other tests, under the same role, may be there too: look only at the names used here.
	count := func(names []string, of ...string) int {
		n := 0
		for _, x := range names {
			if slices.Contains(of, x) {
				n++
			}
		}
		return n
	}
	names, err := e.serversBefore(context.Background(), schemaPushPipelines)
	if err != nil || count(names, "psql", "pg_dump", "launchway-test", "launchway-s70", "launchway-s99") != 0 {
		t.Fatalf("tools and newer servers keep it off: %v %v", names, err)
	}
	for _, name := range []string{"launchway", "launchway-s69", "mystery-agent"} {
		open(name)
	}
	names, err = e.serversBefore(context.Background(), schemaPushPipelines)
	if err != nil || count(names, "launchway", "launchway-s69", "mystery-agent") != 3 {
		t.Fatalf("connections that keep it off: %v %v", names, err)
	}
	olderSeen.Delete(e)
	e.refreshOlder(context.Background())
	if why := e.PipelineModeBlockers(); !slices.Contains(why, "mystery-agent") || e.PipelinePushes() {
		t.Fatalf("the operator is not told why it is off: %v", why)
	}
}
