package engine

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S3 (schema 89): mirrors, the Git storage ledger (generation, refs, packs, maintenance leases), imported
// issues and comments, languages, contributors and an owner's fork switch belong to one Organization. Two Organizations
// hold repositories of the same path, mirrors of the same address and owners of the same name; a third, with nothing in
// it, is the control.

func fillRest(t *testing.T, e *Engine, sc store.Scope, canary string) {
	t.Helper()
	f := e.ForgeRows()
	fillForge(t, f, sc, canary)
	repo := "rep_" + canary
	if err := f.InsertMirror(sc, store.MirrorRow{ID: "mir_" + canary, RepoID: repo, Direction: "pull", URL: "https://upstream.example/same.git", Username: "u-" + canary,
		IntervalSecs: 3600, Enabled: true, Prune: true, State: "pending", NextAt: 10, CreatedAt: 1, CreatedBy: "ada"}); err != nil {
		t.Fatalf("a mirror in %s: %v", canary, err)
	}
	if err := f.InsertMirror(sc, store.MirrorRow{ID: "mir_push_" + canary, RepoID: repo, Direction: "push", URL: "https://upstream.example/same.git", IntervalSecs: 3600,
		Enabled: true, Prune: true, State: "pending", NextAt: 10, CreatedAt: 2}); err != nil {
		t.Fatalf("a push mirror in %s: %v", canary, err)
	}
	if err := f.InsertMirror(sc, store.MirrorRow{ID: "mir_dup_" + canary, RepoID: repo, Direction: "pull", URL: "https://other.example/x.git", NextAt: 10, CreatedAt: 3}); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("a second pull mirror of one repository in %s: %v", canary, err)
	}
	// The storage ledger of the repository: a pack with the same id in both Organizations, a push that moves a ref.
	if err := f.LedgerCreate(sc, repo, 5); err != nil {
		t.Fatal(err)
	}
	pack := store.LedgerPack{ID: "pack-same", BlobKey: "bases/" + string(sc.ID()) + "/forge/" + repo + "/pack-same", Bytes: 100, Objects: 3}
	if err := f.LedgerRegisterPack(sc, repo, pack, 6); err != nil {
		t.Fatal(err)
	}
	gen, err := f.LedgerCommit(context.Background(), sc, repo, []store.LedgerRefUpdate{{Name: "refs/heads/main", New: "sha-" + canary}}, "pack-same", store.LedgerSteps{})
	if err != nil || gen != 1 {
		t.Fatalf("a push in %s: %d %v", canary, gen, err)
	}
	if ok, err := f.LedgerLease(sc, repo, "holder-"+canary, 1<<50, 7); err != nil || !ok {
		t.Fatalf("a lease in %s: %v %v", canary, ok, err)
	}
	// Imported issues and comments, the same numbers in both.
	if _, err := f.ImportIssues(sc, repo, []store.ImportedIssueWith{{Issue: store.ImportedIssueRow{Number: 1, Title: "issue " + canary, State: "open", Body: "body " + canary, Labels: "[]", Assignees: "[]"},
		Comments: []store.ImportedCommentRow{{Number: 1, Position: 0, Author: "bob", Body: "comment " + canary}}}}); err != nil {
		t.Fatal(err)
	}
	// Languages, contributors, and the owner's switch.
	if err := f.LanguagesPut(sc, repo, "sha-"+canary, `{"lang":"`+canary+`"}`, 8); err != nil {
		t.Fatal(err)
	}
	if need, err := f.ContributorsRequest(sc, repo, "90d", "sha-"+canary, 9); err != nil || !need {
		t.Fatalf("contributors in %s: %v %v", canary, need, err)
	}
	if err := f.SetOwnerAllowForks(sc, "ops", canary == "AAA", false, "ada", 10); err != nil {
		t.Fatal(err)
	}
}

func TestTheRestOfTheGitHostingOfOneOrganizationIsNotReachableFromAnother(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	f := e.ForgeRows()
	fillRest(t, e, tb.a, "AAA")
	fillRest(t, e, tb.b, "BBB")

	for _, ask := range []struct {
		from  store.Scope
		other string
	}{{tb.a, "BBB"}, {tb.b, "AAA"}, {tb.c, "AAA"}, {tb.c, "BBB"}} {
		repo, mir := "rep_"+ask.other, "mir_"+ask.other
		var learned []string
		note := func(cond bool, what string) {
			if cond {
				learned = append(learned, what)
			}
		}
		_, err := f.Mirror(ask.from, mir)
		note(err == nil, "mirror by id")
		ms, _ := f.MirrorsOf(ask.from, repo)
		note(len(ms) > 0, "mirrors of the repository")
		all, _ := f.Mirrors(ask.from)
		for _, m := range all {
			note(strings.HasSuffix(m.ID, ask.other), "list of mirrors: "+m.ID)
		}
		_, err = f.PullMirrorOf(ask.from, repo)
		note(err == nil, "pull mirror of the repository")
		due, _ := f.DueMirrors(ask.from, 1<<50, 50)
		for _, m := range due {
			note(strings.HasSuffix(m.ID, ask.other), "due mirrors: "+m.ID)
		}
		ok, _ := f.ClaimMirror(ask.from, mir, "thief", 1<<50, 0)
		note(ok, "claimed another's mirror")
		if lag, _ := f.MirrorLagMS(ask.from, 1<<50); lag > 0 && ask.from == tb.c {
			note(true, "mirror lag of the control")
		}
		ex, _ := f.LedgerExists(ask.from, repo)
		note(ex, "ledger of the repository")
		_, err = f.LedgerGeneration(ask.from, repo)
		note(err == nil, "generation")
		_, err = f.LedgerSnapshot(ask.from, repo)
		note(err == nil, "snapshot")
		packs, _ := f.PacksOf(ask.from, repo)
		note(len(packs) > 0, "packs")
		use, _ := f.BlobInUse(ask.from, "bases/x/forge/"+repo+"/pack-same", "elsewhere", "p", 0, 0)
		note(use, "blob in use")
		pg, _ := f.ImportedIssues(ask.from, repo, store.ImportedQuery{Limit: 50})
		note(pg.Total > 0 || len(pg.Items) > 0, "imported issues")
		if _, _, err := f.ImportedIssue(ask.from, repo, 1); err == nil {
			note(true, "imported issue by number")
		}
		if cs, _ := f.ImportedCommentsOf(ask.from, repo, 1); len(cs) > 0 {
			note(true, "imported comments")
		}
		if _, _, ok, _ := f.LanguagesGet(ask.from, repo); ok {
			note(true, "languages")
		}
		if m, _ := f.LanguagesGetMany(ask.from, []string{repo}); len(m) > 0 {
			note(true, "languages of many")
		}
		if _, ok, _ := f.ContributorsGet(ask.from, repo, "90d"); ok {
			note(true, "contributors")
		}
		if len(learned) > 0 {
			t.Errorf("an Organization learned another's: %v", learned)
		}
	}

	// Writes of one Organization against another's repository change nothing of the other's, and say what a repository
	// that does not exist says.
	a, b := tb.a, tb.b
	repoB := "rep_BBB"
	if err := f.InsertMirror(a, store.MirrorRow{ID: "mir_into_b", RepoID: repoB, Direction: "push", URL: "https://x.example/y.git", NextAt: 1, CreatedAt: 1}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a mirror made for another Organization's repository: %v", err)
	}
	if _, err := f.ImportIssues(a, repoB, []store.ImportedIssueWith{{Issue: store.ImportedIssueRow{Number: 9, Title: "x"}}}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("an import into another Organization's repository: %v", err)
	}
	if err := f.LanguagesPut(a, repoB, "c", "{}", 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("languages for another Organization's repository: %v", err)
	}
	if _, err := f.ContributorsRequest(a, repoB, "90d", "c", 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("contributors for another Organization's repository: %v", err)
	}
	if _, err := f.LedgerCommit(context.Background(), a, repoB, []store.LedgerRefUpdate{{Name: "refs/heads/main", Old: "sha-BBB", New: "evil"}}, "", store.LedgerSteps{}); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a push to another Organization's repository: %v", err)
	}
	if err := f.LedgerConsolidate(context.Background(), a, repoB, 1, "pack-same", 1); err == nil {
		t.Error("a consolidation of another Organization's repository")
	}
	if _, err := f.ForkLedgerCopy(context.Background(), a, repoB, "rep_AAA", 1, nil); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a fork of another Organization's repository: %v", err)
	}
	if _, err := f.LedgerLease(a, repoB, "thief", 1<<50, 1<<40); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a lease for a repository A does not have: %v", err)
	}
	if err := f.LedgerCreate(a, repoB, 1); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a ledger made for a repository A does not have: %v", err)
	}
	if n := scalar(t, e, `SELECT count(*) FROM repo_maintenance WHERE base_id = '`+string(a.ID())+`' AND repo_id = 'rep_BBB'`) + scalar(t, e, `SELECT count(*) FROM repo_generation WHERE base_id = '`+string(a.ID())+`' AND repo_id = 'rep_BBB'`); n != 0 {
		t.Errorf("A holds %d stray ledger rows for B's repository", n)
	}
	_ = f.MarkMirrorsDirty(a, repoB, 99)
	_ = f.UpdateMirror(a, store.MirrorRow{ID: "mir_BBB", Enabled: false, IntervalSecs: 1}, 1)
	_ = f.DeleteMirror(a, "mir_BBB")
	_ = f.DeleteMirror(a, "mir_push_BBB")
	_ = f.ReleaseMirror(a, "mir_BBB")
	_ = f.MirrorPullFailed(a, "mir_BBB", "error", 1, "boom", 1)
	_ = f.MirrorPushDone(a, "mir_push_BBB", "ok", 1, 1, 1, 7, 7, 0)
	_ = f.LedgerFlag(a, repoB, "A flagged B")
	_ = f.DeleteRefRows(a, repoB)
	_ = f.DeleteRepoLedger(a, repoB)
	_ = f.DeletePackRow(a, repoB, "pack-same")
	_ = f.LedgerSetPackState(a, repoB, "pack-same", "live", "retired")
	_ = f.ContributorsFinish(a, repoB, "90d", "sha-BBB", "failed", "boom", 1)
	if started, _ := f.ContributorsStart(a, repoB, "90d", "sha-BBB"); started {
		t.Error("A started B's contributors job")
	}
	if err := f.SetOwnerAllowForks(a, "ops", true, true, "ada", 1); err != nil { // A removes its own switch
		t.Fatal(err)
	}

	// B's data, after all of that.
	if m, err := f.Mirror(b, "mir_BBB"); err != nil || !m.Enabled || m.IntervalSecs != 3600 || m.State != "pending" || m.LastError != "" || m.DirtySince != 0 || m.NextAt != 10 {
		t.Errorf("B's mirror: %+v %v", m, err)
	}
	if m, err := f.Mirror(b, "mir_push_BBB"); err != nil || m.SyncedGen != 0 || m.RefCount != 0 || m.LeaseUntil != 0 {
		t.Errorf("B's push mirror: %+v %v", m, err)
	}
	if s, err := f.LedgerSnapshot(b, repoB); err != nil || s.Gen != 1 || s.Flagged != "" || s.Refs["refs/heads/main"] != "sha-BBB" || len(s.Packs) != 1 || s.Packs[0].State != "live" {
		t.Errorf("B's ledger: %+v %v", s, err)
	}
	if n := scalar(t, e, `SELECT count(*) FROM repo_maintenance WHERE base_id = '`+string(b.ID())+`' AND holder = 'holder-BBB'`); n != 1 {
		t.Errorf("B's lease: %d rows", n)
	}
	if _, _, err := f.ImportedIssue(b, repoB, 1); err != nil {
		t.Errorf("B's imported issue: %v", err)
	}
	if c, _, ok, _ := f.LanguagesGet(b, repoB); !ok || c != "sha-BBB" {
		t.Errorf("B's languages: %q %v", c, ok)
	}
	if r, ok, _ := f.ContributorsGet(b, repoB, "90d"); !ok || r.State != "pending" {
		t.Errorf("B's contributors: %+v %v", r, ok)
	}
	if allow, set, _ := f.OwnerAllowForks(b, "ops"); !set || allow {
		t.Errorf("B's owner switch: allow %v, set %v; want off and set", allow, set) // B's was set to off
	}
	if _, set, _ := f.OwnerAllowForks(a, "ops"); set {
		t.Error("A's switch is still set after A removed it")
	}
	// The pack name that both Organizations use is two rows, and a blob is in use only by the Organization that names it.
	if n := scalar(t, e, `SELECT count(*) FROM repo_packs WHERE pack_id = 'pack-same'`); n != 2 {
		t.Errorf("the pack of the same name in two Organizations: %d rows, want 2", n)
	}
	if use, _ := f.BlobInUse(b, "bases/"+string(b.ID())+"/forge/rep_BBB/pack-same", "elsewhere", "p", 0, 0); !use {
		t.Error("B's own blob is not in use")
	}
	if use, _ := f.BlobInUse(b, "bases/"+string(a.ID())+"/forge/rep_AAA/pack-same", "elsewhere", "p", 0, 0); use {
		t.Error("B can see that A's blob is in use")
	}

	// Removing A's repository (through the trash) removes A's rows of every one of these tables, and B's stay.
	if err := f.MoveRepository(a, "rep_AAA", "ops", "web", store.TrashPrefix+"rep_AAA", "", "", 21, "ada"); err != nil {
		t.Fatal(err)
	}
	if removed, err := f.DeleteRepoRows(a, "rep_AAA"); err != nil || !removed {
		t.Fatalf("removing A's repository: %v %v", removed, err)
	}
	for _, table := range []string{"repo_mirrors", "imported_issues", "imported_comments", "repo_languages", "repo_contributors"} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(a.ID())+`' AND repo_id = 'rep_AAA'`); n != 0 {
			t.Errorf("%s still holds A's removed repository", table)
		}
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(b.ID())+`' AND repo_id = 'rep_BBB'`); n == 0 {
			t.Errorf("%s lost B's rows", table)
		}
	}
	// The storage is removed by the storage package, in its own order, one statement at a time.
	for _, step := range []func() error{func() error { return f.FlagRepoStorage(a, "rep_AAA", "purging") }, func() error { return f.DeleteRefRows(a, "rep_AAA") },
		func() error { return f.DeletePackRow(a, "rep_AAA", "pack-same") }, func() error { return f.DeleteRepoLedger(a, "rep_AAA") }} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"repo_generation", "repo_refs", "repo_packs", "repo_maintenance"} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(a.ID())+`' AND repo_id = 'rep_AAA' AND `+map[string]string{"repo_maintenance": "1 = 1", "repo_generation": "1 = 1", "repo_refs": "1 = 1", "repo_packs": "1 = 1"}[table]); n != 0 {
			t.Errorf("%s still holds A's removed storage: %d", table, n)
		}
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(b.ID())+`' AND repo_id = 'rep_BBB'`); n != 1 {
			t.Errorf("%s has %d rows of B's, want 1", table, n)
		}
	}
}

// The contraction of the keys of these tables runs, keeps its rows, records itself and refuses a column it does not know.
func TestContractGitRestKeysChecksTheColumnsItRebuilds(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	ctx := context.Background()
	sc := e.LiveScope()
	fillRest(t, e, sc, "AAA")
	if _, err := e.db.Exec(`ALTER TABLE repo_packs ADD COLUMN surprise TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractGitRestKeys(ctx, schemaWallRestOfGit); err == nil || !strings.Contains(err.Error(), "surprise") {
		t.Fatalf("a table with an unknown column was rebuilt: %v", err)
	}
	if ok, _ := e.StoreEnv().GitRestKeysAreComposite(); ok {
		t.Fatal("the contraction recorded itself after refusing")
	}
	if n := scalar(t, e, `SELECT count(*) FROM repo_packs`); n != 1 {
		t.Fatalf("rows after the refusal: %d", n)
	}
	if _, err := e.db.Exec(`ALTER TABLE repo_packs DROP COLUMN surprise`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractGitRestKeys(ctx, schemaWallRestOfGit); err != nil {
		t.Fatalf("the contraction at the current schema: %v", err)
	}
	for table, want := range map[string]int{"repo_mirrors": 2, "repo_generation": 1, "repo_refs": 1, "repo_packs": 1, "repo_maintenance": 1, "imported_issues": 1, "imported_comments": 1,
		"repo_languages": 1, "repo_contributors": 1, "owner_fork_settings": 1} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != want {
			t.Errorf("%s after the contraction: %d rows in the default Organization, want %d", table, n, want)
		}
	}
	f := e.ForgeRows()
	// The statements still work on the rebuilt tables, and the keys still say what they said: one pull mirror per
	// repository, one mirror per address and direction.
	if err := f.InsertMirror(sc, store.MirrorRow{ID: "mir_2", RepoID: "rep_AAA", Direction: "pull", URL: "https://other.example/x.git", NextAt: 1, CreatedAt: 1}); !errors.Is(err, store.ErrConflict) {
		t.Errorf("a second pull mirror after the contraction: %v", err)
	}
	if err := f.InsertMirror(sc, store.MirrorRow{ID: "mir_3", RepoID: "rep_AAA", Direction: "push", URL: "https://upstream.example/same.git", NextAt: 1, CreatedAt: 1}); !errors.Is(err, store.ErrConflict) {
		t.Errorf("the same push mirror twice after the contraction: %v", err)
	}
	if err := f.InsertMirror(sc, store.MirrorRow{ID: "mir_4", RepoID: "rep_AAA", Direction: "push", URL: "https://another.example/y.git", NextAt: 1, CreatedAt: 1}); err != nil {
		t.Errorf("another push mirror after the contraction: %v", err)
	}
	if gen, err := f.LedgerCommit(context.Background(), sc, "rep_AAA", []store.LedgerRefUpdate{{Name: "refs/heads/main", Old: "sha-AAA", New: "sha2"}, {Name: "refs/tags/v1", New: "sha2"}}, "pack-same", store.LedgerSteps{}); err != nil || gen != 2 {
		t.Errorf("a push after the contraction: %d %v", gen, err)
	}
	var stale *store.LedgerStale
	if _, err := f.LedgerCommit(context.Background(), sc, "rep_AAA", []store.LedgerRefUpdate{{Name: "refs/heads/main", Old: "sha-AAA", New: "sha3"}}, "", store.LedgerSteps{}); !errors.As(err, &stale) || stale.Have != "sha2" {
		t.Errorf("a stale push after the contraction: %v", err)
	}
	if _, err := f.ImportIssues(sc, "rep_AAA", []store.ImportedIssueWith{{Issue: store.ImportedIssueRow{Number: 1, Title: "again", Labels: "[]", Assignees: "[]"}}}); err != nil {
		t.Errorf("an import after the contraction: %v", err)
	}
	if err := f.LanguagesPut(sc, "rep_AAA", "c2", "{}", 1); err != nil {
		t.Errorf("languages after the contraction: %v", err)
	}
	if err := f.SetOwnerAllowForks(sc, "ops", false, false, "ada", 2); err != nil {
		t.Errorf("a fork switch after the contraction: %v", err)
	}
	// Run again: nothing happens.
	if err := e.StoreEnv().ContractGitRestKeys(ctx, schemaWallRestOfGit); err != nil {
		t.Fatal(err)
	}
	if info, err := e.Schema(ctx); err != nil || info.Minimum != schemaWallRestOfGit {
		t.Errorf("the lowest schema a build may run against after the contraction: %+v %v", info, err)
	}
}

// Rows written by a database at schema 88 (no base_id) land in the default Organization when it is upgraded to 89, with
// an older server's statements still working beside the new columns.
func TestUpgradeFromSchema88KeepsTheRestOfTheGitHostingInTheDefaultOrganization(t *testing.T) {
	addr := testdb.Empty(t)
	clk := newClock()
	old := mustOpenAs(t, addr, clk, schemaWallPulls, &syncBuffer{})
	for _, q := range []string{
		`INSERT INTO repo_mirrors(id, repo_id, direction, url) VALUES('mir_old','rep_old','pull','https://example.com/old.git')`,
		`INSERT INTO repo_generation(repo_id, gen) VALUES('rep_old', 3)`,
		`INSERT INTO repo_refs(repo_id, name, target, updated_gen) VALUES('rep_old','refs/heads/main','sha-old',3)`,
		`INSERT INTO repo_packs(repo_id, pack_id, blob_key, bytes, state, born_gen) VALUES('rep_old','pk1','bases/bs_default/forge/rep_old/pk1',10,'live',1)`,
		`INSERT INTO repo_maintenance(repo_id, holder, until_at) VALUES('rep_old','old-server',1)`,
		`INSERT INTO imported_issues(repo_id, number, title) VALUES('rep_old',1,'an old issue')`,
		`INSERT INTO imported_comments(repo_id, issue_number, position, body) VALUES('rep_old',1,0,'an old comment')`,
		`INSERT INTO repo_languages(repo_id, commit_sha, data) VALUES('rep_old','c','{"x":1}')`,
		`INSERT INTO repo_contributors(repo_id, period, commit_sha, state) VALUES('rep_old','90d','c','done')`,
		`INSERT INTO owner_fork_settings(owner, allow_forks) VALUES('ops', 0)`,
	} {
		if _, err := old.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	old.Close()
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	for _, table := range []string{"repo_mirrors", "repo_generation", "repo_refs", "repo_packs", "repo_maintenance", "imported_issues", "imported_comments", "repo_languages", "repo_contributors", "owner_fork_settings"} {
		if n := scalar(t, cur, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != 1 {
			t.Errorf("%s after the upgrade: %d rows in the default Organization", table, n)
		}
	}
	f, sc := cur.ForgeRows(), cur.LiveScope()
	if m, err := f.Mirror(sc, "mir_old"); err != nil || m.URL != "https://example.com/old.git" {
		t.Errorf("an old mirror: %+v %v", m, err)
	}
	if s, err := f.LedgerSnapshot(sc, "rep_old"); err != nil || s.Gen != 3 || s.Refs["refs/heads/main"] != "sha-old" || len(s.Packs) != 1 {
		t.Errorf("an old ledger: %+v %v", s, err)
	}
	if is, cs, err := f.ImportedIssue(sc, "rep_old", 1); err != nil || is.Title != "an old issue" || len(cs) != 1 {
		t.Errorf("an old imported issue: %+v %v %v", is, cs, err)
	}
	if c, d, ok, _ := f.LanguagesGet(sc, "rep_old"); !ok || c != "c" || d != `{"x":1}` {
		t.Errorf("old languages: %q %q %v", c, d, ok)
	}
	if r, ok, _ := f.ContributorsGet(sc, "rep_old", "90d"); !ok || r.State != "done" {
		t.Errorf("old contributors: %+v %v", r, ok)
	}
	if allow, set, _ := f.OwnerAllowForks(sc, "ops"); !set || allow {
		t.Errorf("an old owner switch: %v %v", allow, set)
	}
	// An older server's statements (no base_id) still work against the upgraded tables.
	for _, q := range []string{
		`INSERT INTO repo_refs(repo_id, name, target, updated_gen) VALUES('rep_old2','refs/heads/main','x',1)`,
		`INSERT INTO repo_generation(repo_id, gen) VALUES('rep_old2', 0)`,
		`INSERT INTO repo_packs(repo_id, pack_id, blob_key, bytes, state) VALUES('rep_old2','pk','k',1,'pending')`,
		`INSERT INTO repo_mirrors(id, repo_id, direction, url) VALUES('mir_old2','rep_old2','push','https://example.com/p.git')`,
		`INSERT INTO imported_issues(repo_id, number, title) VALUES('rep_old2',1,'x')`,
		`INSERT INTO owner_fork_settings(owner, allow_forks) VALUES('ops2', 1)`,
	} {
		if _, err := cur.db.Exec(q); err != nil {
			t.Errorf("a statement of the build of schema 88 against schema 89: %s: %v", q, err)
		}
	}
}

// The commit point of a push is bound by its context: behind a held writer (SQLite) or a held row lock (PostgreSQL) it
// gives up within the bound with an error that says so and changes nothing; a context that ends before the commit leaves
// nothing half written.
func TestTheCommitPointOfAPushHonoursItsContext(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	f := e.ForgeRows()
	fillRest(t, e, tb.a, "AAA")
	repo := "rep_AAA"
	move := []store.LedgerRefUpdate{{Name: "refs/heads/main", Old: "sha-AAA", New: "sha-NEW"}, {Name: "refs/heads/topic", New: "sha-NEW"}}
	unchanged := func(what string) {
		t.Helper()
		s, err := f.LedgerSnapshot(tb.a, repo)
		if err != nil || s.Gen != 1 || len(s.Refs) != 1 || s.Refs["refs/heads/main"] != "sha-AAA" {
			t.Errorf("after %s the ledger is %+v %v", what, s, err)
		}
	}

	// A regression must fail in seconds, not hang to the package timeout: the sequence runs under a watchdog, and the held
	// transaction is released however it ends.
	var once sync.Once
	finished := make(chan struct{})
	held, release := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		defer once.Do(func() { close(release) })
		// Hold the repository's generation row (PostgreSQL) or the writer (SQLite) from another transaction.
		done := make(chan error, 1)
		go func() {
			done <- e.StoreEnv().Do(tb.a, true, func(q *store.Q) error {
				if e.db.pg {
					var g int64
					if err := q.QueryRow(`SELECT gen FROM repo_generation WHERE base_id = ? AND repo_id = ? FOR UPDATE`, q.Base(), repo).Scan(&g); err != nil {
						return err
					}
				}
				close(held)
				<-release
				return nil
			})
		}()
		<-held
		ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
		start := time.Now()
		_, err := f.LedgerCommit(ctx, tb.a, repo, move, "", store.LedgerSteps{})
		cancel()
		if !errors.Is(err, store.ErrTimedOut) || time.Since(start) > 5*time.Second {
			t.Errorf("a commit behind a held lock: %v after %v", err, time.Since(start))
		}
		once.Do(func() { close(release) })
		if err := <-done; err != nil {
			t.Errorf("the transaction that held the lock: %v", err)
		}
		unchanged("a commit that timed out")

		// A context that has ended before the commit starts.
		dead, stop := context.WithCancel(context.Background())
		stop()
		if _, err := f.LedgerCommit(dead, tb.a, repo, move, "", store.LedgerSteps{}); !errors.Is(err, store.ErrTimedOut) {
			t.Errorf("a commit with an ended context: %v", err)
		}
		unchanged("a commit with an ended context")

		// A context that ends between the refs and the commit: the transaction is rolled back, the push is not committed.
		mid, stopMid := context.WithCancel(context.Background())
		_, err = f.LedgerCommit(mid, tb.a, repo, move, "", store.LedgerSteps{AfterRefs: func() error { stopMid(); return nil }})
		if err == nil || !errors.Is(err, store.ErrTimedOut) {
			t.Errorf("a commit whose context ended before it committed: %v", err)
		}
		unchanged("a commit whose context ended before it committed")

		// With time to spare it commits.
		ok, cancel2 := context.WithTimeout(context.Background(), time.Minute)
		defer cancel2()
		if gen, err := f.LedgerCommit(ok, tb.a, repo, move, "", store.LedgerSteps{}); err != nil || gen != 2 {
			t.Errorf("a commit within its bound: %d %v", gen, err)
		}
	}()
	select {
	case <-finished:
	case <-time.After(45 * time.Second):
		once.Do(func() { close(release) })
		t.Fatal("the commit point did not honour its bound: the test was still waiting after 45 seconds")
	}
}
