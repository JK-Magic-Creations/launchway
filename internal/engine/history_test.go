package engine

import (
	"sync"

	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/jk-magic-creations/launchway/internal/testdb"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

const historyPipeline = "pipeline: demo\nsteps:\n  a: {image: x, run: y}\n"

// finishedRun makes a run, gives its step some log lines and ends it.
func finishedRun(t *testing.T, e *Engine, lines ...string) string {
	t.Helper()
	id := create(t, e, historyPipeline, Trigger{Event: "push", Branch: "main", SHA: "abc1234def", Actor: "ada"})
	j := take(t, e)
	var ll []LogLine
	for _, s := range lines {
		ll = append(ll, LogLine{Stream: "stdout", Text: s})
	}
	if err := e.AppendLogs(j.LeaseID, ll); err != nil {
		t.Fatal(err)
	}
	ok(t, e, j, nil)
	return id
}

func countRows(t *testing.T, e *Engine, table, runID string) int {
	t.Helper()
	col := "run_id"
	if table == "runs" {
		col = "id"
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM `+table+` WHERE `+col+` = ?`, runID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRetentionArchivesThenPrunes(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	old := finishedRun(t, e, "compiling widgets", "all good")
	clk.Add(100 * 24 * time.Hour)
	recent := finishedRun(t, e, "newer")
	if err := pruneRunsNow(e, ctx); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e, "runs", old) != 0 || countRows(t, e, "logs", old) != 0 || countRows(t, e, "events", old) != 0 || countRows(t, e, "steps", old) != 0 {
		t.Fatal("the old run was not removed")
	}
	if countRows(t, e, "runs", recent) != 1 || countRows(t, e, "logs", recent) != 1 {
		t.Fatal("the recent run was removed")
	}
	row, err := e.ArchiveEntry(ctx, old)
	if err != nil || row.Actor != "ada" || row.Branch != "main" || !strings.HasPrefix(row.SHA, "abc1234") || row.Status != "succeeded" || row.BundleDigest == "" {
		t.Fatalf("index %+v, %v", row, err)
	}
	// Search the index.
	for name, f := range map[string]store.ArchiveFilter{"actor": {Actor: "ada"}, "commit prefix": {Commit: "ABC12"}, "branch": {Branch: "main"}, "status": {Status: "succeeded"}} {
		got, err := e.SearchArchive(ctx, f)
		if err != nil || len(got) != 1 {
			t.Errorf("%s: %v %v", name, got, err)
		}
	}
	if got, _ := e.SearchArchive(ctx, store.ArchiveFilter{Actor: "grace"}); len(got) != 0 {
		t.Errorf("another actor found %v", got)
	}
	// The bundle opens read-only.
	v, err := e.OpenArchivedRun(ctx, old, true)
	if err != nil || len(v.Events) == 0 || v.LogLines["a"][1] != 2 || len(v.Run) == 0 {
		t.Fatalf("view %+v %v", v, err)
	}
	lines, att, err := e.ArchivedLogs(ctx, old, "a", 0, 0, 0, "WIDGETS")
	if err != nil || att != 1 || len(lines) != 1 || lines[0].Text != "compiling widgets" {
		t.Fatalf("logs %v %d %v", lines, att, err)
	}
	var raw bytes.Buffer
	if err := e.CopyBundle(ctx, old, false, true, func(store.ArchiveRow) (io.Writer, error) { return &raw, nil }); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw.Bytes(), []byte(`"t":"end"`)) {
		t.Fatal("the bundle has no end")
	}
	if _, _, err := e.ArchivedLogs(ctx, "run_nope", "a", 0, 0, 0, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown run: %v", err)
	}
}

func TestRetentionSparesKeptAndReferencedRuns(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	kept := finishedRun(t, e, "x")
	plain := finishedRun(t, e, "y")
	audited := finishedRun(t, e, "z")
	if err := e.KeepRun(ctx, kept, true); err != nil {
		t.Fatal(err)
	}
	if err := e.KeepRun(ctx, "run_nope", true); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	clk.Add(100 * 24 * time.Hour)
	off := ArchiveOff
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{Archive: &off}, "root"); err != nil {
		t.Fatal(err)
	}
	if err := e.Audit(AuditEntry{At: e.now().UnixMilli(), User: "ada", Action: "run.cancel", Target: audited + "/a", Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}
	// An audit entry about the run holds it back while the trail still holds the entry's age.
	if err := e.Audit(AuditEntry{At: e.now().Add(-101 * 24 * time.Hour).UnixMilli(), User: "ada", Action: "x", Target: "none", Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}
	if err := pruneRunsNow(e, ctx); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e, "runs", kept) != 1 {
		t.Error("a kept run was pruned")
	}
	if countRows(t, e, "runs", plain) != 0 {
		t.Error("a plain old run was not pruned with archiving off")
	}
	if countRows(t, e, "runs", audited) != 1 {
		t.Error("a run with audit entries was pruned while they are newer than it")
	}
	if got, _ := e.SearchArchive(ctx, store.ArchiveFilter{}); len(got) != 0 {
		t.Errorf("archiving was off but %d runs were archived", len(got))
	}
}

func TestHistoryPolicyRules(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	p, err := e.HistoryPolicy(ctx)
	if err != nil || p.RunDays != 90 || p.AuditDays != 400 || p.Archive != ArchiveAuto || !p.ArchiveActive {
		t.Fatalf("defaults %+v %v", p, err)
	}
	d := func(n int) *int { return &n }
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{Project: "demo", RunDays: d(30)}, "root"); !errors.Is(err, ErrInvalid) {
		t.Errorf("a shorter Repository override: %v", err)
	}
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{RunDays: d(3)}, "root"); !errors.Is(err, ErrInvalid) {
		t.Errorf("too few days: %v", err)
	}
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{Project: "demo", RunDays: d(180)}, "root"); err != nil {
		t.Fatal(err)
	}
	p, _ = e.HistoryPolicy(ctx)
	if len(p.Overrides) != 1 || p.Overrides[0].RunDays != 180 {
		t.Fatalf("overrides %+v", p.Overrides)
	}
	// The override holds a 100 day old run of that Flight but not one of another.
	id := finishedRun(t, e, "x")
	clk.Add(100 * 24 * time.Hour)
	if err := pruneRunsNow(e, ctx); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e, "runs", id) != 1 {
		t.Error("the override did not keep the run")
	}
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{Project: "demo", RunDays: d(0)}, "root"); err != nil {
		t.Fatal(err)
	}
	if err := pruneRunsNow(e, ctx); err != nil {
		t.Fatal(err)
	}
	if countRows(t, e, "runs", id) != 0 {
		t.Error("the run stayed after the override was removed")
	}
}

func TestCrossRunLogSearchIsBounded(t *testing.T) {
	e, _ := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		finishedRun(t, e, "needle one", "hay", "NEEDLE two")
	}
	var hits []LogHit
	res, err := e.SearchLogs(ctx, LogSearch{Query: "needle", MaxMatches: 4}, func(h LogHit) error { hits = append(hits, h); return nil })
	if err != nil || len(hits) != 4 || !res.Truncated || res.Matches != 4 {
		t.Fatalf("%d hits, %+v, %v", len(hits), res, err)
	}
	hits = nil
	if _, err := e.SearchLogs(ctx, LogSearch{Query: "needle", OnlyProjects: []string{"other"}}, func(h LogHit) error { hits = append(hits, h); return nil }); err != nil || len(hits) != 0 {
		t.Fatalf("a Repository the caller cannot read: %d %v", len(hits), err)
	}
	if _, err := e.SearchLogs(ctx, LogSearch{Query: "n"}, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("one letter: %v", err)
	}
	runs, _ := e.ListRuns(RunFilter{Actor: "ada", Commit: "ABC12", Branch: "main"})
	if len(runs) != 3 {
		t.Fatalf("filters found %d", len(runs))
	}
	if runs, _ = e.ListRuns(RunFilter{Commit: "zzz"}); len(runs) != 0 {
		t.Fatal("a commit that is not there")
	}
}

func TestAuditChainVerifiesAndFindsTheBreak(t *testing.T) {
	e, _ := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	// Entries an older server wrote, with no hash.
	for i := 0; i < 3; i++ {
		if _, err := e.db.Exec(`INSERT INTO audit(at, username, source, action, project, target, outcome, detail, token_id, token_name) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			int64(1000+i), "ada", "", "old.entry", "", "t", "ok", "", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	chk, err := e.VerifyAudit(ctx)
	if err != nil || !chk.OK || chk.Pending != 3 {
		t.Fatalf("before chaining %+v %v", chk, err)
	}
	for i := 0; i < 3; i++ {
		if err := e.Audit(AuditEntry{At: int64(2000 + i), User: "bob", Action: "new.entry", Target: "t", Outcome: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	chk, err = e.VerifyAudit(ctx)
	if err != nil || !chk.OK || chk.Chained < 6 || chk.Pending != 0 || chk.Head == nil {
		t.Fatalf("after %+v %v", chk, err)
	}
	var n int
	var out bytes.Buffer
	if err := e.ExportAudit(ctx, 0, 0, func(r store.AuditRow) error { n++; return json.NewEncoder(&out).Encode(r) }); err != nil || n < 6 {
		t.Fatalf("exported %d %v", n, err)
	}
	m := 0
	if err := e.ExportAudit(ctx, 2001, 2002, func(r store.AuditRow) error { m++; return nil }); err != nil || m != 1 {
		t.Fatalf("a range exported %d: %v", m, err)
	}
	// Change one entry: the check names it.
	var id int64
	if err := e.db.QueryRow(`SELECT id FROM audit WHERE action = 'new.entry' ORDER BY id LIMIT 1 OFFSET 1`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE audit SET outcome = 'denied' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	chk, _ = e.VerifyAudit(ctx)
	if chk.OK || chk.Break == nil || chk.Break.ID != id {
		t.Fatalf("a changed entry: %+v", chk)
	}
	// Remove one instead: the entry after it is the break.
	if _, err := e.db.Exec(`UPDATE audit SET outcome = 'ok' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`DELETE FROM audit WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	chk, _ = e.VerifyAudit(ctx)
	if chk.OK || chk.Break == nil || chk.Break.ID <= id {
		t.Fatalf("a removed entry: %+v", chk)
	}
}

func TestAuditRetentionKeepsTheChainWhole(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	now := clk.Now()
	for i := 0; i < 5; i++ {
		at := now.Add(-time.Duration(500-i) * 24 * time.Hour).UnixMilli() // older than 400 days
		if err := e.Audit(AuditEntry{At: at, User: "ada", Action: "old", Target: "t", Outcome: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 3; i++ {
		if err := e.Audit(AuditEntry{At: now.UnixMilli() + int64(i), User: "ada", Action: "fresh", Target: "t", Outcome: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := pruneAuditNow(e, ctx); err != nil {
		t.Fatal(err)
	}
	var old, fresh int
	_ = e.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action = 'old'`).Scan(&old)
	_ = e.db.QueryRow(`SELECT COUNT(*) FROM audit WHERE action = 'fresh'`).Scan(&fresh)
	if old != 0 || fresh != 3 {
		t.Fatalf("old %d fresh %d", old, fresh)
	}
	chk, err := e.VerifyAudit(ctx)
	if err != nil || !chk.OK || chk.Chained != 3 {
		t.Fatalf("after pruning %+v %v", chk, err)
	}
}

func pruneRunsNow(e *Engine, ctx context.Context) error {
	pol, err := e.HistoryPolicy(ctx)
	if err != nil {
		return err
	}
	return e.pruneRuns(ctx, pol)
}

func pruneAuditNow(e *Engine, ctx context.Context) error {
	pol, err := e.HistoryPolicy(ctx)
	if err != nil {
		return err
	}
	return e.pruneAudit(ctx, pol)
}

// An installation that had Sorties before history came deletes nothing until an administrator turns pruning on, and can
// see what would go first.
func TestUpgradeDeletesNothingUntilAdministratorSaysSo(t *testing.T) {
	addr, clk := testdb.New(t), newClock()
	old := mustOpenAs(t, addr, clk, schemaExpressions, &syncBuffer{})
	retrofitWallColumns(t, old) // the run is made by the current roster and caches code, which the wall keyed by Organization
	id := finishedRun(t, old, "x")
	removeWallColumns(t, old) // and the database is as an installation of that age had it again when it is upgraded
	old.Close()
	clk.Add(200 * 24 * time.Hour)
	e := openStore(t, addr, clk, t.TempDir(), ArtifactOptions{})
	ctx := context.Background()
	pol, err := e.HistoryPolicy(ctx)
	if err != nil || pol.Pruning {
		t.Fatalf("policy %+v %v", pol, err)
	}
	pv, err := e.PreviewHistory(ctx)
	if err != nil || pv.Pruning || pv.Runs.Count != 1 || pv.Blocked == "" {
		t.Fatalf("preview %+v %v", pv, err)
	}
	e.pruneHistory(ctx)
	time.Sleep(300 * time.Millisecond)
	if countRows(t, e, "runs", id) != 1 {
		t.Fatal("an upgrade removed a Flight")
	}
	on := true
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{Pruning: &on}, "root"); err != nil {
		t.Fatal(err)
	}
	if err := pruneRunsNow(e, ctx); err != nil || countRows(t, e, "runs", id) != 0 {
		t.Fatalf("after turning it on: %v", err)
	}
}

// With archive auto and no blob store there is nowhere to keep a copy: nothing is removed unless archive is off.
func TestNoRemovalWithoutACopyUnlessArchiveIsOff(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	id := finishedRun(t, e, "x")
	clk.Add(100 * 24 * time.Hour)
	e.arts.Store = nil // no blob store
	if err := pruneRunsNow(e, ctx); err != nil || countRows(t, e, "runs", id) != 1 {
		t.Fatalf("removed with no copy: %v", err)
	}
	off := ArchiveOff
	if _, err := e.SetHistoryPolicy(ctx, HistoryChange{Archive: &off}, "root"); err != nil {
		t.Fatal(err)
	}
	if err := pruneRunsNow(e, ctx); err != nil || countRows(t, e, "runs", id) != 0 {
		t.Fatalf("archive off: %v", err)
	}
}

// Someone who may read a Flight but not the Logbook sees the entries about an archived Sortie as places in the chain.
func TestArchivedAuditEntriesAreHiddenFromViewers(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	id := finishedRun(t, e, "x")
	if err := e.Audit(AuditEntry{At: clk.Now().UnixMilli(), User: "ada", Action: "run.cancel", Target: id, Outcome: "ok", Detail: "SECRETWORDS"}); err != nil {
		t.Fatal(err)
	}
	clk.Add(100 * 24 * time.Hour)
	if err := pruneRunsNow(e, ctx); err != nil {
		t.Fatal(err)
	}
	v, err := e.OpenArchivedRun(ctx, id, false)
	if err != nil || len(v.Audit) != 1 || bytes.Contains(v.Audit[0], []byte("SECRETWORDS")) || !bytes.Contains(v.Audit[0], []byte("hash")) {
		t.Fatalf("viewer's audit %s %v", v.Audit, err)
	}
	v, _ = e.OpenArchivedRun(ctx, id, true)
	if !bytes.Contains(v.Audit[0], []byte("SECRETWORDS")) {
		t.Fatal("an administrator does not see the entry")
	}
	var lines bytes.Buffer
	if err := e.CopyBundle(ctx, id, false, false, func(store.ArchiveRow) (io.Writer, error) { return &lines, nil }); err != nil || bytes.Contains(lines.Bytes(), []byte("SECRETWORDS")) {
		t.Fatalf("the lines leak: %v", err)
	}
	if err := e.CopyBundle(ctx, id, true, false, func(store.ArchiveRow) (io.Writer, error) { return &lines, nil }); !errors.Is(err, ErrInvalid) {
		t.Fatalf("the raw file for a viewer: %v", err)
	}
}

// A Sortie that is kept while it is being pruned stops the pruning and keeps what remains.
func TestKeptDuringPruningStopsIt(t *testing.T) {
	e, clk := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	id := finishedRun(t, e, "x")
	clk.Add(100 * 24 * time.Hour)
	if err := e.KeepRun(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	c := store.PruneCandidate{ID: id, Project: "demo", CreatedAt: 0}
	pol, _ := e.HistoryPolicy(ctx)
	if done, err := e.pruneOne(ctx, c, pol, 0); done || err != nil || countRows(t, e, "runs", id) != 1 {
		t.Fatalf("a kept Flight: %v %v", done, err)
	}
	if err := e.KeepRun(ctx, id, false); err != nil {
		t.Fatal(err)
	}
	// Claim it, then keep it before the removal starts: the removal ends and releases the claim.
	if ok, _ := store.ClaimRun(ctx, e.Database(), id, e.now().UnixMilli()); !ok {
		t.Fatal("no claim")
	}
	if err := e.KeepRun(ctx, id, true); err != nil {
		t.Fatal(err)
	}
	if err := e.removeRun(ctx, id); !errors.Is(err, errPinned) || countRows(t, e, "logs", id) != 1 {
		t.Fatalf("removal went on: %v", err)
	}
}

// An entry an older server writes after a newer one has chained later entries is chained at the end and verifies.
func TestRollingUpgradeLateEntryIsNotABreak(t *testing.T) {
	e, _ := newStoreEngine(t, ArtifactOptions{})
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if err := e.Audit(AuditEntry{At: int64(100 + i), User: "bob", Action: "new", Target: "t", Outcome: "ok"}); err != nil {
			t.Fatal(err)
		}
	}
	// The older server's entry got an ID below the newest chained one (a slower transaction).
	if _, err := e.db.Exec(`INSERT INTO audit(id, at, username, source, action, project, target, outcome, detail, token_id, token_name) VALUES(1000000,?,?,?,?,?,?,?,?,?,?)`,
		int64(5), "ada", "", "late", "", "t", "ok", "", "", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.Audit(AuditEntry{At: 200, User: "bob", Action: "newer", Target: "t", Outcome: "ok"}); err != nil {
		t.Fatal(err)
	}
	chk, err := e.VerifyAudit(ctx)
	if err != nil || !chk.OK || chk.Pending != 0 {
		t.Fatalf("after the late entry %+v %v", chk, err)
	}
	if err := pruneAuditNow(e, ctx); err != nil {
		t.Fatal(err)
	}
}

// Two servers on one database prune the same old Sortie: one bundle, one removal, no error.
func TestTwoServersPruneOnce(t *testing.T) {
	addr, clk := testdb.New(t), newClock()
	dir := t.TempDir()
	a := openStore(t, addr, clk, dir, ArtifactOptions{})
	b := openStore(t, addr, clk, dir, ArtifactOptions{})
	ctx := context.Background()
	id := finishedRun(t, a, "x", "y")
	clk.Add(100 * 24 * time.Hour)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, e := range []*Engine{a, b} {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = pruneRunsNow(e, ctx) }()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, _ := a.SearchArchive(ctx, store.ArchiveFilter{})
	if len(rows) != 1 || countRows(t, a, "runs", id) != 0 {
		t.Fatalf("%d bundles, run left %d", len(rows), countRows(t, a, "runs", id))
	}
	if _, _, err := a.ArchivedLogs(ctx, id, "a", 0, 0, 0, ""); err != nil {
		t.Fatal(err)
	}
}
