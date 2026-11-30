package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S3 (schema 88): pull requests with their numbers, people, revisions, links to Flights, reviews, comments,
// merge queue entries, viewed marks and a repository's pull request settings belong to one Organization. Two
// Organizations hold repositories of the same path, pull requests of the same number and comments of the same words; a
// third, with nothing in it, is the control.

func fillPulls(t *testing.T, e *Engine, sc store.Scope, canary string) {
	t.Helper()
	f, p := e.ForgeRows(), e.PullRows()
	fillForge(t, f, sc, canary)
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: "fork_" + canary, ConnectionID: "con_" + canary, Home: "bob", Name: "web", Path: "bob/web", DefaultBranch: "main", Visibility: "private", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	repo := "rep_" + canary
	id, number, err := p.CreatePull(sc, store.PullNew{ID: "pul_" + canary, RepoID: repo, Author: "ada", Title: "Fix " + canary, Body: "body " + canary, SourceBranch: "topic", TargetBranch: "main",
		Labels: `["` + canary + `"]`, HeadSHA: "h1" + canary, BaseSHA: "b1" + canary, MergeBase: "m1", Assignees: []string{"ada"}, Reviewers: []string{"grace"}}, 100)
	if err != nil || id != "pul_"+canary || number != 1 {
		t.Fatalf("a pull request in %s: %q %d %v", canary, id, number, err)
	}
	// A second one from the fork, and the number moves on in this Organization only.
	if _, n, err := p.CreatePull(sc, store.PullNew{ID: "pul_f_" + canary, RepoID: repo, SourceRepo: "fork_" + canary, Author: "bob", Title: "From a fork " + canary, SourceBranch: "t2", TargetBranch: "main", Labels: "[]"}, 101); err != nil || n != 2 {
		t.Fatalf("a pull request from a fork in %s: %d %v", canary, n, err)
	}
	if err := p.AddPullComment(sc, id, store.PullCommentRow{ID: "pcm_" + canary, Author: "grace", Body: "comment " + canary, Path: "a.go", ThreadID: "pcm_" + canary, Side: "new", Line: 3, CreatedAt: 102, UpdatedAt: 102}); err != nil {
		t.Fatal(err)
	}
	if err := p.AddPullReview(sc, id, store.PullReviewRow{ID: "prv_" + canary, Author: "grace", Verdict: "approve", Body: "ok " + canary, Role: "operator", Groups: "[]", CreatedAt: 103}); err != nil {
		t.Fatal(err)
	}
	if err := p.AddPullRevision(sc, id, "h2"+canary, "b1"+canary, true, "ada", 104); err != nil {
		t.Fatal(err)
	}
	if err := p.LinkPullRun(sc, id, "run_"+canary, "h1"+canary, 105); err != nil {
		t.Fatal(err)
	}
	if err := p.EnqueuePull(sc, id, repo, "main", "squash", "ada", 0, "h1"+canary, "waiting", 106); err != nil {
		t.Fatal(err)
	}
	if err := p.SetPullViewed(sc, id, "grace", map[string]string{"a.go": "blob" + canary}, []string{"a.go"}, 107); err != nil {
		t.Fatal(err)
	}
	if err := p.SetPullSettings(sc, repo, store.PullSettingsRow{AllowMerge: true, AllowSquash: true, DefaultMethod: "squash", DismissStale: true, MergeTemplate: "m " + canary, Extra: `{"assign":"owners"}`}, "ada", 108); err != nil {
		t.Fatal(err)
	}
	if err := p.SetPullAutoMerge(sc, id, "squash", "ada", 109); err != nil {
		t.Fatal(err)
	}
}

func TestPullRequestsOfOneOrganizationAreNotReachableFromAnother(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	p := e.PullRows()
	fillPulls(t, e, tb.a, "AAA")
	fillPulls(t, e, tb.b, "BBB")

	for _, ask := range []struct {
		from  store.Scope
		other string
	}{{tb.a, "BBB"}, {tb.b, "AAA"}} {
		repo, pull := "rep_"+ask.other, "pul_"+ask.other
		var learned []string
		if _, err := p.PullByNumber(ask.from, repo, 1); err == nil {
			learned = append(learned, "pull request by repository and number")
		}
		if _, err := p.PullByID(ask.from, pull); err == nil {
			learned = append(learned, "pull request by id")
		}
		if rows, total, _ := p.ListPulls(ask.from, repo, store.PullFilter{Limit: 50}); len(rows) > 0 || total > 0 {
			learned = append(learned, "list")
		}
		if rows, _ := p.OpenPulls(ask.from, repo, store.PullBySource, "topic"); len(rows) > 0 {
			learned = append(learned, "open pull requests of a branch")
		}
		if c, _ := p.PullComments(ask.from, pull); len(c) > 0 {
			learned = append(learned, "comments")
		}
		if _, err := p.PullComment(ask.from, pull, "pcm_"+ask.other); err == nil {
			learned = append(learned, "comment by id")
		}
		if r, _ := p.PullReviews(ask.from, pull); len(r) > 0 {
			learned = append(learned, "reviews")
		}
		if r, _ := p.PullRevisions(ask.from, pull); len(r) > 0 {
			learned = append(learned, "revisions")
		}
		if q, _ := p.PullQueue(ask.from, repo, "main"); len(q) > 0 {
			learned = append(learned, "queue")
		}
		if q, _ := p.PullQueueEntry(ask.from, pull); q != nil {
			learned = append(learned, "queue entry")
		}
		if b, _ := p.QueuedPullBranches(ask.from); len(b) > 1 {
			learned = append(learned, "queued branches")
		}
		if v, _ := p.PullViewed(ask.from, pull, "grace"); len(v) > 0 {
			learned = append(learned, "viewed marks")
		}
		if s, _ := p.PullSettings(ask.from, repo); s != nil {
			learned = append(learned, "settings")
		}
		if n, _ := p.OpenReviewRequests(ask.from, repo, "grace"); n > 0 {
			learned = append(learned, "review requests")
		}
		if _, err := p.ForkPullOf(ask.from, repo, 1); err == nil {
			learned = append(learned, "fork gate")
		}
		if len(learned) > 0 {
			t.Errorf("an Organization learned another's: %v", learned)
		}
		// Every refusal is the control's.
		_, errA := p.PullByNumber(ask.from, repo, 1)
		_, errC := p.PullByNumber(tb.c, repo, 1)
		sameError(t, "pull request by number", errA, errC)
		_, errA = p.PullByID(ask.from, pull)
		_, errC = p.PullByID(tb.c, pull)
		sameError(t, "pull request by id", errA, errC)
		_, errA = p.PullComment(ask.from, pull, "pcm_"+ask.other)
		_, errC = p.PullComment(tb.c, pull, "pcm_"+ask.other)
		sameError(t, "comment by id", errA, errC)
		_, errA = p.PullReview(ask.from, pull, "prv_"+ask.other)
		_, errC = p.PullReview(tb.c, pull, "prv_"+ask.other)
		sameError(t, "review by id", errA, errC)
		// Writes: a pull request cannot be opened on, commented on, reviewed, queued, edited, merged or closed in another's.
		_, _, errA = p.CreatePull(ask.from, store.PullNew{ID: "pul_x", RepoID: repo, Author: "a", Title: "t", SourceBranch: "s", TargetBranch: "main", Labels: "[]"}, 1)
		_, _, errC = p.CreatePull(tb.c, store.PullNew{ID: "pul_x", RepoID: repo, Author: "a", Title: "t", SourceBranch: "s", TargetBranch: "main", Labels: "[]"}, 1)
		sameError(t, "opening a pull request in another's repository", errA, errC)
		_, _, errA = p.CreatePull(ask.from, store.PullNew{ID: "pul_x", RepoID: repo, Author: "a", Title: "t", SourceBranch: "s", TargetBranch: "main", Number: 7, Labels: "[]"}, 1)
		_, _, errC = p.CreatePull(tb.c, store.PullNew{ID: "pul_x", RepoID: repo, Author: "a", Title: "t", SourceBranch: "s", TargetBranch: "main", Number: 7, Labels: "[]"}, 1)
		sameError(t, "opening a pull request with a number", errA, errC)
		errA = p.AddPullComment(ask.from, pull, store.PullCommentRow{ID: "pcm_x", Author: "a", Body: "x"})
		errC = p.AddPullComment(tb.c, pull, store.PullCommentRow{ID: "pcm_x", Author: "a", Body: "x"})
		sameError(t, "commenting", errA, errC)
		errA = p.AddPullReview(ask.from, pull, store.PullReviewRow{ID: "prv_x", Author: "a", Verdict: "approve", Groups: "[]"})
		errC = p.AddPullReview(tb.c, pull, store.PullReviewRow{ID: "prv_x", Author: "a", Verdict: "approve", Groups: "[]"})
		sameError(t, "reviewing", errA, errC)
		errA = p.AddPullPerson(ask.from, pull, "reviewer", "mallory", "a", 1)
		errC = p.AddPullPerson(tb.c, pull, "reviewer", "mallory", "a", 1)
		sameError(t, "asking a reviewer", errA, errC)
		errA = p.AddPullRevision(ask.from, pull, "h", "b", false, "a", 1)
		errC = p.AddPullRevision(tb.c, pull, "h", "b", false, "a", 1)
		sameError(t, "adding a revision", errA, errC)
		errA = p.LinkPullRun(ask.from, pull, "run_x", "h", 1)
		errC = p.LinkPullRun(tb.c, pull, "run_x", "h", 1)
		sameError(t, "linking a run", errA, errC)
		errA = p.EnqueuePull(ask.from, pull, repo, "main", "merge", "a", 100, "h", "waiting", 1)
		errC = p.EnqueuePull(tb.c, pull, repo, "main", "merge", "a", 100, "h", "waiting", 1)
		sameError(t, "queueing", errA, errC)
		errA = p.SetPullViewed(ask.from, pull, "a", map[string]string{"x": "y"}, []string{"x"}, 1)
		errC = p.SetPullViewed(tb.c, pull, "a", map[string]string{"x": "y"}, []string{"x"}, 1)
		sameError(t, "marking viewed", errA, errC)
		errA = p.SetPullSettings(ask.from, repo, store.PullSettingsRow{DefaultMethod: "merge", AllowMerge: true}, "a", 1)
		errC = p.SetPullSettings(tb.c, repo, store.PullSettingsRow{DefaultMethod: "merge", AllowMerge: true}, "a", 1)
		sameError(t, "saving settings", errA, errC)
		errA = p.EditPull(ask.from, pull, store.PullEdit{Body: ptr("taken")}, 1)
		errC = p.EditPull(tb.c, pull, store.PullEdit{Body: ptr("taken")}, 1)
		sameError(t, "editing", errA, errC)
		errA = p.EditPullComment(ask.from, pull, "pcm_"+ask.other, "taken", "", false, 1)
		errC = p.EditPullComment(tb.c, pull, "pcm_"+ask.other, "taken", "", false, 1)
		sameError(t, "editing a comment", errA, errC)
		errA = p.ResolvePullThread(ask.from, pull, "pcm_"+ask.other, "a", true, 1)
		errC = p.ResolvePullThread(tb.c, pull, "pcm_"+ask.other, "a", true, 1)
		sameError(t, "resolving a thread", errA, errC)
		errA = p.DismissPullReview(ask.from, pull, "prv_"+ask.other, "a", "x")
		errC = p.DismissPullReview(tb.c, pull, "prv_"+ask.other, "a", "x")
		sameError(t, "dismissing a review", errA, errC)
		errA = p.SetPullEdits(ask.from, repo, 1, true)
		errC = p.SetPullEdits(tb.c, repo, 1, true)
		if errA == nil || errC == nil || errA.Error() != errC.Error() {
			t.Errorf("maintainer edits: %v and %v", errA, errC)
		}
		// A pull request cannot be opened from another Organization's repository as its fork.
		_, _, errA = p.CreatePull(ask.from, store.PullNew{ID: "pul_y", RepoID: "rep_" + map[string]string{"AAA": "BBB", "BBB": "AAA"}[ask.other], SourceRepo: "fork_" + ask.other, Author: "a", Title: "t", SourceBranch: "s", TargetBranch: "main", Labels: "[]"}, 1)
		if !errors.Is(errA, store.ErrNotFound) {
			t.Errorf("a fork of another Organization's repository was accepted as a source: %v", errA)
		}
		// Merging, closing, reopening, auto-merge, tips and the judgment change nothing there.
		if landed, err := p.MergePull(ask.from, pull, "c", "merge", "a", 1); err != nil || landed {
			t.Errorf("merging another's pull request: %v %v", landed, err)
		}
		_ = p.ClosePull(ask.from, pull, "a", 1)
		_ = p.MovePullTips(ask.from, pull, "x", "y", "z", 1)
		_ = p.SetPullJudgment(ask.from, pull, "h1"+ask.other, "b1"+ask.other, store.PullJudgment{State: "clean", Files: "[]"}, 1)
		_ = p.SetPullQueue(ask.from, pull, "removed", "", "gone", 1)
		_ = p.SetPullQueueRuns(ask.from, pull, `["x"]`, 1)
		_ = p.DeletePullQueueEntry(ask.from, pull)
		_ = p.DeletePullComment(ask.from, pull, "pcm_"+ask.other, 1)
		_ = p.ClearPullViewed(ask.from, pull, "grace", []string{"a.go"})
		_ = p.RemovePullPerson(ask.from, pull, "reviewer", "grace")
		_ = p.ReanchorPullComment(ask.from, pull, "pcm_"+ask.other, 9, 9, "z", true)
		_ = p.MarkPullCommentApplied(ask.from, pull, "pcm_"+ask.other, "z")
		_ = p.ApproveRunHead(ask.from, repo, 1, "z")
	}

	// Every Organization's own rows are its own, under the same numbers and names, untouched by the attempts above.
	for _, c := range []string{"AAA", "BBB"} {
		sc := tb.a
		if c == "BBB" {
			sc = tb.b
		}
		row, err := p.PullByNumber(sc, "rep_"+c, 1)
		if err != nil || row.ID != "pul_"+c || row.Title != "Fix "+c || row.State != "open" || row.Body != "body "+c || row.Labels != `["`+c+`"]` || row.HeadSHA != "h1"+c ||
			row.AutoMerge != "squash" || row.Revisions != 2 || len(row.People) != 2 || len(row.Runs) != 1 || row.Runs[0] != "run_"+c || row.MergeState != "unknown" {
			t.Errorf("%s pull request: %+v %v", c, row, err)
		}
		if two, err := p.PullByNumber(sc, "rep_"+c, 2); err != nil || two.SourceRepo != "fork_"+c {
			t.Errorf("%s pull request from a fork: %+v %v", c, two, err)
		}
		if rows, total, _ := p.ListPulls(sc, "rep_"+c, store.PullFilter{Limit: 50}); len(rows) != 2 || total != 2 {
			t.Errorf("%s list: %d of %d", c, len(rows), total)
		}
		if cs, _ := p.PullComments(sc, "pul_"+c); len(cs) != 1 || cs[0].Body != "comment "+c || cs[0].Resolved || cs[0].Deleted || cs[0].Outdated || cs[0].AppliedSHA != "" {
			t.Errorf("%s comments: %+v", c, cs)
		}
		if rs, _ := p.PullReviews(sc, "pul_"+c); len(rs) != 1 || rs[0].State != "submitted" || rs[0].Body != "ok "+c {
			t.Errorf("%s reviews: %+v", c, rs)
		}
		if q, _ := p.PullQueue(sc, "rep_"+c, "main"); len(q) != 1 || q[0].State != "waiting" || q[0].Method != "squash" || q[0].Position != 1 || q[0].Seq != 1 || q[0].Title != "Fix "+c {
			t.Errorf("%s queue: %+v", c, q)
		}
		if v, _ := p.PullViewed(sc, "pul_"+c, "grace"); len(v) != 1 || v[0].Blob != "blob"+c {
			t.Errorf("%s viewed: %+v", c, v)
		}
		if s, _ := p.PullSettings(sc, "rep_"+c); s == nil || s.MergeTemplate != "m "+c || s.DefaultMethod != "squash" {
			t.Errorf("%s settings: %+v", c, s)
		}
		if n, _ := p.OpenReviewRequests(sc, "rep_"+c, "grace"); n != 1 {
			t.Errorf("%s review requests: %d", c, n)
		}
		if got, _ := p.AutoMergeCandidates(sc); len(got) != 1 || got[0].ID != "pul_"+c {
			t.Errorf("%s auto-merge candidates: %+v", c, got)
		}
		if fp, err := p.ForkPullOf(sc, "rep_"+c, 2); err != nil || fp.SourceRepo != "fork_"+c {
			t.Errorf("%s fork gate: %+v %v", c, fp, err)
		}
	}
	// The control has none of it, and its numbers start from 1 like theirs.
	if rows, total, _ := p.ListPulls(tb.c, "rep_AAA", store.PullFilter{Limit: 50}); len(rows) != 0 || total != 0 {
		t.Errorf("the empty Organization lists pull requests: %d", len(rows))
	}
	if got, _ := p.AutoMergeCandidates(tb.c); len(got) != 0 {
		t.Errorf("the empty Organization has auto-merge candidates: %+v", got)
	}
	if got, _ := p.PullActivity(tb.c, []string{"rep_AAA", "rep_BBB"}, "", 0, 50); len(got) != 0 {
		t.Errorf("the empty Organization's activity: %+v", got)
	}
	if got, _ := p.PullActivity(tb.a, []string{"rep_AAA", "rep_BBB"}, "", 0, 50); len(got) != 2 || strings.Contains(got[0].Title+got[1].Title, "BBB") {
		t.Errorf("A's activity names B's pull requests: %+v", got)
	}
	if m, _ := p.OpenPullCounts(tb.a); m["rep_BBB"] != 0 || m["rep_AAA"] != 2 {
		t.Errorf("A's counts: %v", m)
	}

	// The two Organizations' queues are numbered on their own, and a sweep in one finds only its own branches.
	for _, sc := range []store.Scope{tb.a, tb.b} {
		if bs, _ := p.QueuedPullBranches(sc); len(bs) != 1 {
			t.Errorf("queued branches: %v", bs)
		}
	}
	if in, _ := p.PullInboxRequested(tb.a, "reviewer", "grace", "nobody"); len(in) != 1 || in[0].Title != "Fix AAA" {
		t.Errorf("A's inbox: %+v", in)
	}

	// Closing, merging and deleting happen in their own Organization only; the repository's removal takes its pull
	// requests with it there and no other.
	if err := p.ClosePull(tb.a, "pul_AAA", "ada", 200); err != nil {
		t.Fatal(err)
	}
	if row, _ := p.PullByID(tb.b, "pul_BBB"); row.State != "open" {
		t.Errorf("B's pull request after A closed its own: %+v", row)
	}
	f := e.ForgeRows()
	if err := f.MoveRepository(tb.a, "rep_AAA", "ops", "gone", ".trash/ops/gone", "", "", 30, "ada"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.DeleteRepoRows(tb.a, "rep_AAA"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PullByID(tb.a, "pul_AAA"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("A's pull request after its repository went: %v", err)
	}
	for _, table := range []string{"pull_comments", "pull_reviews", "pull_revisions", "pull_runs", "pull_people", "pull_viewed", "pull_queue"} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(tb.a.ID())+`' AND pull_id IN ('pul_AAA', 'pul_f_AAA')`); n != 0 {
			t.Errorf("%s still holds %d rows of A's removed repository", table, n)
		}
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(tb.b.ID())+`' AND pull_id IN ('pul_BBB', 'pul_f_BBB')`); n == 0 {
			t.Errorf("%s lost B's rows when A's repository went", table)
		}
	}
	for _, table := range []string{"pull_counters", "repo_pull_settings"} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(tb.a.ID())+`' AND repo_id = 'rep_AAA'`); n != 0 {
			t.Errorf("%s still holds A's removed repository", table)
		}
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = '`+string(tb.b.ID())+`' AND repo_id = 'rep_BBB'`); n != 1 {
			t.Errorf("%s lost B's row", table)
		}
	}
	if row, err := p.PullByID(tb.b, "pul_BBB"); err != nil || row.State != "open" || len(row.People) != 2 {
		t.Errorf("B's pull request after A's repository went: %+v %v", row, err)
	}
}

func ptr[T any](v T) *T { return &v }

// The contraction of the pull request keys runs, keeps its rows, records itself and refuses a column it does not know.
func TestContractPullsKeysChecksTheColumnsItRebuilds(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	ctx := context.Background()
	sc := e.LiveScope()
	fillPulls(t, e, sc, "AAA")
	if _, err := e.db.Exec(`ALTER TABLE pull_comments ADD COLUMN surprise TEXT NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractPullsKeys(ctx, schemaWallPulls); err == nil || !strings.Contains(err.Error(), "surprise") {
		t.Fatalf("a table with an unknown column was rebuilt: %v", err)
	}
	if ok, _ := e.StoreEnv().PullsKeysAreComposite(); ok {
		t.Fatal("the contraction recorded itself after refusing")
	}
	if n := scalar(t, e, `SELECT count(*) FROM pull_comments`); n != 1 {
		t.Fatalf("rows after the refusal: %d", n)
	}
	if _, err := e.db.Exec(`ALTER TABLE pull_comments DROP COLUMN surprise`); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreEnv().ContractPullsKeys(ctx, schemaWallPulls); err != nil {
		t.Fatalf("the contraction at the current schema: %v", err)
	}
	for table, want := range map[string]int{"pull_counters": 1, "pull_requests": 2, "pull_people": 2, "pull_revisions": 3, "pull_runs": 1, "pull_reviews": 1, "pull_comments": 1,
		"pull_queue": 1, "pull_viewed": 1, "repo_pull_settings": 1} {
		if n := scalar(t, e, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != want {
			t.Errorf("%s after the contraction: %d rows in the default Organization, want %d", table, n, want)
		}
	}
	p := e.PullRows()
	if row, err := p.PullByNumber(sc, "rep_AAA", 1); err != nil || row.Title != "Fix AAA" || row.Revisions != 2 {
		t.Errorf("a pull request after the contraction: %+v %v", row, err)
	}
	// The statements still work on the rebuilt tables: a number is handed out, a queue entry numbered, a comment added.
	if _, n, err := p.CreatePull(sc, store.PullNew{ID: "pul_new", RepoID: "rep_AAA", Author: "ada", Title: "after", SourceBranch: "x", TargetBranch: "main", Labels: "[]"}, 300); err != nil || n != 3 {
		t.Errorf("a pull request after the contraction: %d %v", n, err)
	}
	if err := p.EnqueuePull(sc, "pul_new", "rep_AAA", "main", "merge", "ada", 0, "h", "waiting", 301); err != nil {
		t.Errorf("queueing after the contraction: %v", err)
	}
	if q, _ := p.PullQueue(sc, "rep_AAA", "main"); len(q) != 2 || q[1].Seq != 2 {
		t.Errorf("the queue after the contraction: %+v", q)
	}
	if err := p.SetPullSettings(sc, "rep_AAA", store.PullSettingsRow{AllowMerge: true, DefaultMethod: "merge", Extra: "{}"}, "ada", 302); err != nil {
		t.Errorf("settings after the contraction: %v", err)
	}
	// Run again: nothing happens.
	if err := e.StoreEnv().ContractPullsKeys(ctx, schemaWallPulls); err != nil {
		t.Fatal(err)
	}
	if info, err := e.Schema(ctx); err != nil || info.Minimum != schemaWallPulls {
		t.Errorf("the lowest schema a build may run against after the contraction: %+v %v", info, err)
	}
}

// Rows written by a database at schema 87 (no base_id) land in the default Organization when it is upgraded to 88, with
// an older server's statements still working beside the new columns.
func TestUpgradeFromSchema87KeepsPullRequestsInTheDefaultOrganization(t *testing.T) {
	addr := testdb.Empty(t)
	clk := newClock()
	old := mustOpenAs(t, addr, clk, schemaWallGitRules, &syncBuffer{})
	for _, q := range []string{
		`INSERT INTO pull_requests(id, repo_id, number, title, author, source_branch, target_branch) VALUES('pul_old','rep_old',1,'old one','ada','f','main')`,
		`INSERT INTO pull_counters(repo_id, next_number) VALUES('rep_old', 2)`,
		`INSERT INTO pull_people(pull_id, kind, name) VALUES('pul_old','reviewer','grace')`,
		`INSERT INTO pull_revisions(pull_id, seq, head_sha, base_sha) VALUES('pul_old',1,'h','b')`,
		`INSERT INTO pull_runs(pull_id, run_id) VALUES('pul_old','run_old')`,
		`INSERT INTO pull_reviews(id, pull_id, author, verdict) VALUES('prv_old','pul_old','grace','approve')`,
		`INSERT INTO pull_comments(id, pull_id, author, body) VALUES('pcm_old','pul_old','grace','hello')`,
		`INSERT INTO pull_queue(pull_id, repo_id, branch) VALUES('pul_old','rep_old','main')`,
		`INSERT INTO pull_viewed(pull_id, person, path) VALUES('pul_old','grace','a.go')`,
		`INSERT INTO repo_pull_settings(repo_id, default_method) VALUES('rep_old','squash')`,
	} {
		if _, err := old.db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	old.Close()
	cur := mustOpenAs(t, addr, clk, 0, &syncBuffer{})
	for _, table := range []string{"pull_requests", "pull_counters", "pull_people", "pull_revisions", "pull_runs", "pull_reviews", "pull_comments", "pull_queue", "pull_viewed", "repo_pull_settings"} {
		if n := scalar(t, cur, `SELECT count(*) FROM `+table+` WHERE base_id = 'bs_default'`); n != 1 {
			t.Errorf("%s after the upgrade: %d rows in the default Organization", table, n)
		}
	}
	p, sc := cur.PullRows(), cur.LiveScope()
	row, err := p.PullByNumber(sc, "rep_old", 1)
	if err != nil || row.ID != "pul_old" || len(row.People) != 1 || row.Revisions != 1 || len(row.Runs) != 1 {
		t.Fatalf("an old pull request: %+v %v", row, err)
	}
	if cs, _ := p.PullComments(sc, "pul_old"); len(cs) != 1 || cs[0].Body != "hello" {
		t.Errorf("old comments: %+v", cs)
	}
	if q, _ := p.PullQueue(sc, "rep_old", "main"); len(q) != 1 || q[0].Seq != 1 {
		t.Errorf("old queue: %+v", q)
	}
	if s, _ := p.PullSettings(sc, "rep_old"); s == nil || s.DefaultMethod != "squash" {
		t.Errorf("old settings: %+v", s)
	}
	// An older server's statements (no base_id) still work against the upgraded tables.
	if _, err := cur.db.Exec(`INSERT INTO pull_queue(pull_id, repo_id, branch) VALUES('pul_old2','rep_old','main')`); err != nil {
		t.Errorf("a statement of the build of schema 87 against schema 88: %v", err)
	}
	if _, err := cur.db.Exec(`INSERT INTO pull_counters(repo_id, next_number) VALUES('rep_old2', 2)`); err != nil {
		t.Errorf("a statement of the build of schema 87 against schema 88: %v", err)
	}
}

// An older build inserts a queue entry without a seq: before the keys are rebuilt that must keep working beside the new
// build's entries (no duplicate key, no jumping the queue), and after the rebuild the numbers go on from the highest.
func TestQueueEntriesOfMixedBuildsAreNumberedOnce(t *testing.T) {
	e := mustOpenAs(t, testdb.New(t), newClock(), 0, &syncBuffer{})
	sc, p := e.LiveScope(), e.PullRows()
	fillPulls(t, e, sc, "AAA")
	if _, _, err := p.CreatePull(sc, store.PullNew{ID: "pul_2", RepoID: "rep_AAA", Author: "a", Title: "t2", SourceBranch: "b2", TargetBranch: "main", Labels: "[]"}, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.CreatePull(sc, store.PullNew{ID: "pul_3", RepoID: "rep_AAA", Author: "a", Title: "t3", SourceBranch: "b3", TargetBranch: "main", Labels: "[]"}, 1); err != nil {
		t.Fatal(err)
	}
	// fillPulls queued pul_AAA with the new build; an older build queues pul_2; the new build queues pul_3.
	if _, err := e.db.Exec(`INSERT INTO pull_queue(pull_id, repo_id, branch) VALUES('pul_2','rep_AAA','main')`); err != nil {
		t.Fatalf("an older build's insert after the new build's: %v", err)
	}
	if err := p.EnqueuePull(sc, "pul_3", "rep_AAA", "main", "merge", "a", 0, "h", "waiting", 5); err != nil {
		t.Fatalf("the new build's insert after an older build's: %v", err)
	}
	if _, err := e.db.Exec(`INSERT INTO pull_queue(pull_id, repo_id, branch) VALUES('pul_x','rep_AAA','other')`); err != nil {
		t.Fatalf("an older build's insert again: %v", err)
	}
	q, _ := p.PullQueue(sc, "rep_AAA", "main")
	if len(q) != 2 { // pul_2 has no pull request row to join with in this test's older insert only if it was not created; it was
		t.Logf("queue: %+v", q)
	}
	var order []string
	for _, x := range q {
		order = append(order, x.PullID)
	}
	if strings.Join(order, ",") != "pul_AAA,pul_2,pul_3" {
		t.Errorf("queue order %v, want entries in the order they were made", order)
	}
	if err := e.StoreEnv().ContractPullsKeys(context.Background(), schemaWallPulls); err != nil {
		t.Fatal(err)
	}
	if err := p.EnqueuePull(sc, "pul_AAA", "rep_AAA", "main", "merge", "a", 0, "h", "waiting", 6); err != nil {
		t.Fatal(err)
	}
	q, _ = p.PullQueue(sc, "rep_AAA", "main")
	if last := q[len(q)-1]; last.PullID != "pul_AAA" || last.Seq <= q[len(q)-2].Seq {
		t.Errorf("after the rebuild: %+v", q)
	}
}

// Pruning a Flight removes the pull requests' links to it in every Organization, each under its own scope.
func TestPruningAFlightUnlinksItFromEveryOrganizationsPullRequests(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	fillPulls(t, e, tb.a, "AAA")
	fillPulls(t, e, tb.b, "BBB")
	p := e.PullRows()
	if err := p.LinkPullRun(tb.b, "pul_BBB", "run_AAA", "h", 1); err != nil { // the same run id, linked in the other Organization
		t.Fatal(err)
	}
	e.unlinkPullRuns("run_AAA")
	if row, _ := p.PullByID(tb.a, "pul_AAA"); len(row.Runs) != 0 {
		t.Errorf("A still links the pruned Flight: %v", row.Runs)
	}
	row, _ := p.PullByID(tb.b, "pul_BBB")
	if len(row.Runs) != 1 || row.Runs[0] != "run_BBB" {
		t.Errorf("B's links after A's Flight was pruned: %v", row.Runs)
	}
}
