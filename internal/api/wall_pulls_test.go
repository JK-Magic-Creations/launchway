package api

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jk-magic-creations/launchway/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The wall, stage S3 (schema 88): pull requests, their comments, reviews, review requests, viewed marks, merge queue
// and settings belong to the Organization of the request. Two Organizations hold repositories of the same path and pull
// requests of the same number; A's credentials against B's pull requests (by number, by comment or review id, by
// repository) answer exactly like ones that do not exist, for read, list, create, update, merge, close and delete.

// pushBranch pushes a branch with one commit that carries the canary to the repository of base.
func (g *wallGit) pushBranch(t *testing.T, base, path, branch, canary string) {
	t.Helper()
	dir := t.TempDir()
	g.mustGit(t, base, dir, "clone", "-q", g.remote(base, path), ".")
	g.mustGit(t, base, dir, "checkout", "-q", "-b", branch)
	if err := os.WriteFile(filepath.Join(dir, branch+".txt"), []byte(canary+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.mustGit(t, base, dir, "add", "-A")
	g.mustGit(t, base, dir, "commit", "-q", "-m", canary+" on "+branch)
	g.mustGit(t, base, dir, "push", "-q", "origin", "HEAD:refs/heads/"+branch)
}

func (g *wallGit) openPull(t *testing.T, base, path, branch, title string) (number int, out string) {
	t.Helper()
	out = g.mustAs(t, base, "POST", "/api/v1/repositories/"+path+"/pulls", fmt.Sprintf(`{"title":%q,"source_branch":%q,"target_branch":"main","labels":["l-%s"]}`, title, branch, base))
	var v struct {
		Number int `json:"number"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || v.Number == 0 {
		t.Fatalf("opening a pull request in %s: %s %v", base, out, err)
	}
	return v.Number, out
}

func idOf(t *testing.T, out string) string {
	t.Helper()
	var v struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil || v.ID == "" {
		t.Fatalf("no id in %s", out)
	}
	return v.ID
}

func TestPullRequestsAreOneOrganizationsOwn(t *testing.T) {
	g := newWallGit(t)
	g.create(t, "acme", "ops", "web", "ACME-CANARY")
	g.create(t, "bravo", "ops", "web", "BRAVO-CANARY")
	g.create(t, "bravo", "bravo-only", "vault", "BRAVO-VAULT")
	g.pushBranch(t, "acme", "ops/web", "topic", "ACME-CANARY")
	g.pushBranch(t, "bravo", "ops/web", "topic", "BRAVO-CANARY")
	g.pushBranch(t, "bravo", "ops/web", "second", "BRAVO-CANARY")
	g.pushBranch(t, "bravo", "bravo-only/vault", "topic", "BRAVO-VAULT")

	// The same repository path and the same number: acme's #1 and bravo's #1, and bravo's #2 which acme has no match for.
	an, _ := g.openPull(t, "acme", "ops/web", "topic", "ACME fix")
	bn, _ := g.openPull(t, "bravo", "ops/web", "topic", "BRAVO fix")
	bn2, _ := g.openPull(t, "bravo", "ops/web", "second", "BRAVO second")
	_, _ = g.openPull(t, "bravo", "bravo-only/vault", "topic", "BRAVO vault change")
	if an != 1 || bn != 1 || bn2 != 2 {
		t.Fatalf("numbers: acme %d, bravo %d and %d (each Organization numbers its own)", an, bn, bn2)
	}

	// Conversation, reviews, review requests, viewed marks and settings, each with its Organization's canary.
	comment := func(base string) string {
		return idOf(t, g.mustAs(t, base, "POST", "/api/v1/repositories/ops/web/pulls/1/comments", fmt.Sprintf(`{"body":"comment of %s @grace"}`, base)))
	}
	acmeComment, bravoComment := comment("acme"), comment("bravo")
	review := func(base string) string {
		return idOf(t, g.mustAs(t, base, "POST", "/api/v1/repositories/ops/web/pulls/1/reviews", fmt.Sprintf(`{"verdict":"comment","body":"review of %s"}`, base)))
	}
	acmeReview, bravoReview := review("acme"), review("bravo")
	for _, base := range []string{"acme", "bravo"} {
		g.mustAs(t, base, "POST", "/api/v1/repositories/ops/web/pulls/1/review-requests", `{"reviewers":["grace-`+base+`"]}`)
		g.mustAs(t, base, "PUT", "/api/v1/repositories/ops/web/pulls/1/viewed", `{"paths":["topic.txt"],"viewed":true}`)
		g.mustAs(t, base, "PUT", "/api/v1/repositories/ops/web/pull-settings", fmt.Sprintf(`{"default_method":"squash","merge_message_template":"%s {title}"}`, base))
		g.mustAs(t, base, "PUT", "/api/v1/repositories/ops/web/merge-rules", fmt.Sprintf(`{"rules":[{"pattern":"main","required_approvals":0,"required_checks":["check-%s"]}]}`, base))
	}
	g.mustAs(t, "bravo", "PATCH", "/api/v1/repositories/ops/web/pulls/2", `{"title":"BRAVO second, edited"}`)

	// Each reads its own, and only its own, wherever the answer shows pull request text.
	for _, c := range []struct{ mine, other string }{{"acme", "BRAVO"}, {"bravo", "ACME"}} {
		for _, path := range []string{"/pulls?state=all", "/pulls/1", "/pulls/1/conversation", "/pulls/1/comments", "/pull-settings", "/merge-rules", "/pulls/1/viewed", "/pulls/1/commits", "/pulls/1/files"} {
			method := "GET"
			if path == "/pulls/1/comments" {
				method = "GET"
			}
			code, body := g.as(t, c.mine, method, "/api/v1/repositories/ops/web"+path, "")
			if path == "/pulls/1/comments" {
				continue // there is no listing at that address; the conversation is the list
			}
			if code != 200 || strings.Contains(body, c.other) || strings.Contains(body, "check-"+map[string]string{"acme": "bravo", "bravo": "acme"}[c.mine]) || strings.Contains(body, "grace-"+map[string]string{"acme": "bravo", "bravo": "acme"}[c.mine]) {
				t.Errorf("%s reads %s: %d %s", c.mine, path, code, body)
			}
		}
	}
	if body := g.mustAs(t, "acme", "GET", "/api/v1/repositories/ops/web/pulls?state=all", ""); !strings.Contains(body, "ACME fix") || strings.Contains(body, "BRAVO") || !strings.Contains(body, `"total":1`) {
		t.Errorf("acme's list: %s", body)
	}
	if body := g.mustAs(t, "bravo", "GET", "/api/v1/repositories/ops/web/pulls?state=all", ""); !strings.Contains(body, "BRAVO fix") || !strings.Contains(body, "BRAVO second, edited") || strings.Contains(body, "ACME") || !strings.Contains(body, `"total":2`) {
		t.Errorf("bravo's list: %s", body)
	}
	if body := g.mustAs(t, "acme", "GET", "/api/v1/repositories/ops/web/pulls/1/conversation", ""); !strings.Contains(body, "comment of acme") || !strings.Contains(body, "review of acme") || strings.Contains(body, "bravo") {
		t.Errorf("acme's conversation: %s", body)
	}
	// A third Organization with no repository has none of it, and answers as a repository that is nowhere.
	if code, body := g.as(t, "empty", "GET", "/api/v1/repositories/ops/web/pulls", ""); code != 404 {
		t.Errorf("the empty Organization's list: %d %s", code, body)
	}

	// A asks for B's pull requests, comments and reviews, by number, by id and by repository: the answer of one that does not exist.
	const repo = "/api/v1/repositories/ops/web"
	type ask struct{ method, tail, body string }
	byNumber := []ask{
		{"GET", "", ""}, {"PATCH", "", `{"title":"taken"}`}, {"PATCH", "", `{"state":"closed"}`}, {"POST", "/merge", `{}`}, {"POST", "/revert", `{}`},
		{"GET", "/files", ""}, {"GET", "/patch", ""}, {"GET", "/commits", ""}, {"GET", "/conversation", ""}, {"POST", "/comments", `{"body":"taken"}`},
		{"POST", "/reviews", `{"verdict":"approve","body":"taken"}`}, {"POST", "/review-requests", `{"reviewers":["mallory"]}`}, {"DELETE", "/review-requests/grace-bravo", ""},
		{"GET", "/queue", ""}, {"POST", "/queue", `{}`}, {"DELETE", "/queue", ""}, {"POST", "/update-branch", `{}`}, {"GET", "/viewed", ""},
		{"PUT", "/viewed", `{"paths":["x"],"viewed":true}`}, {"PUT", "/maintainer-edits", `{"allow":true}`}, {"POST", "/approve-run", `{}`}, {"GET", "/conflicts", ""},
		{"POST", "/conflicts/resolve", `{}`}, {"GET", "/owners", ""}, {"POST", "/suggestions/apply", `{"comments":["x"]}`},
	}
	for _, c := range byNumber {
		code, body := g.as(t, "acme", c.method, repo+"/pulls/2"+c.tail, c.body)
		ctl, ctlBody := g.as(t, "acme", c.method, repo+"/pulls/99"+c.tail, c.body)
		if code != 404 || code != ctl || strings.ReplaceAll(body, "/pulls/2", "/pulls/N") != strings.ReplaceAll(ctlBody, "/pulls/99", "/pulls/N") {
			t.Errorf("%s pulls/2%s from another Organization: %d %s, but a pull request that does not exist is %d %s", c.method, c.tail, code, body, ctl, ctlBody)
		}
	}
	byID := []ask{
		{"PATCH", "/comments/ID", `{"body":"taken"}`}, {"DELETE", "/comments/ID", ""}, {"POST", "/comments/ID/apply", `{}`}, {"PATCH", "/comments/ID", `{"resolved":true}`},
	}
	for _, c := range byID {
		code, body := g.as(t, "acme", c.method, repo+"/pulls/1"+strings.Replace(c.tail, "ID", bravoComment, 1), c.body)
		ctl, ctlBody := g.as(t, "acme", c.method, repo+"/pulls/1"+strings.Replace(c.tail, "ID", "pcm_nothere", 1), c.body)
		if code != 404 || code != ctl || strings.ReplaceAll(body, bravoComment, "ID") != strings.ReplaceAll(ctlBody, "pcm_nothere", "ID") {
			t.Errorf("%s pulls/1%s from another Organization: %d %s, but a comment that does not exist is %d %s", c.method, c.tail, code, body, ctl, ctlBody)
		}
	}
	code, body := g.as(t, "acme", "POST", repo+"/pulls/1/reviews/"+bravoReview+"/dismiss", `{"reason":"taken"}`)
	ctl, ctlBody := g.as(t, "acme", "POST", repo+"/pulls/1/reviews/prv_nothere/dismiss", `{"reason":"taken"}`)
	if code != 404 || code != ctl || strings.ReplaceAll(body, bravoReview, "ID") != strings.ReplaceAll(ctlBody, "prv_nothere", "ID") {
		t.Errorf("dismissing another Organization's review: %d %s, but one that does not exist is %d %s", code, body, ctl, ctlBody)
	}
	// A repository that only B has.
	for _, c := range []ask{
		{"GET", "/pulls", ""}, {"POST", "/pulls", `{"title":"t","source_branch":"topic","target_branch":"main"}`}, {"GET", "/pulls/1", ""}, {"PATCH", "/pulls/1", `{"title":"taken"}`},
		{"POST", "/pulls/1/merge", `{}`}, {"GET", "/pull-settings", ""}, {"PUT", "/pull-settings", `{"default_method":"merge"}`}, {"GET", "/merge-rules", ""},
		{"PUT", "/merge-rules", `{"rules":[]}`}, {"GET", "/compare?base=main&head=topic", ""}, {"POST", "/pulls/from-fork", `{"head":"acme:topic","title":"t"}`},
	} {
		code, body := g.as(t, "acme", c.method, "/api/v1/repositories/bravo-only/vault"+c.tail, c.body)
		ctl, ctlBody := g.as(t, "acme", c.method, "/api/v1/repositories/nothing/there"+c.tail, c.body)
		if code != 404 || code != ctl || strings.ReplaceAll(body, "bravo-only/vault", "R") != strings.ReplaceAll(ctlBody, "nothing/there", "R") {
			t.Errorf("%s %s of B's repository: %d %s, but a repository that is nowhere is %d %s", c.method, c.tail, code, body, ctl, ctlBody)
		}
	}
	// A pull request from a fork that only B's Organization has is refused as a fork that is nowhere.
	code, body = g.as(t, "acme", "POST", repo+"/pulls/from-fork", `{"head":"bravo-only/vault:topic","title":"t"}`)
	ctl, ctlBody = g.as(t, "acme", "POST", repo+"/pulls/from-fork", `{"head":"nothing/there:topic","title":"t"}`)
	if code/100 != 4 || code != ctl || strings.ReplaceAll(body, "bravo-only/vault", "R") != strings.ReplaceAll(ctlBody, "nothing/there", "R") {
		t.Errorf("a pull request from another Organization's fork: %d %s, but from one that is nowhere %d %s", code, body, ctl, ctlBody)
	}

	// None of it changed anything: B's pull requests, comments and reviews are as they were, and A's too.
	if body := g.mustAs(t, "bravo", "GET", repo+"/pulls?state=all", ""); strings.Contains(body, "taken") || strings.Contains(body, "closed") || !strings.Contains(body, `"total":2`) {
		t.Errorf("bravo's pull requests after acme's attempts: %s", body)
	}
	if body := g.mustAs(t, "bravo", "GET", repo+"/pulls/1/conversation", ""); strings.Contains(body, "taken") || !strings.Contains(body, bravoComment) || !strings.Contains(body, bravoReview) || strings.Contains(body, "dismissed") {
		t.Errorf("bravo's conversation after acme's attempts: %s", body)
	}
	if body := g.mustAs(t, "acme", "GET", repo+"/pulls/1/conversation", ""); !strings.Contains(body, acmeComment) || !strings.Contains(body, acmeReview) {
		t.Errorf("acme's conversation: %s", body)
	}
	// What is stored says whose it is.
	for _, c := range []struct{ table, where string }{{"pull_requests", "id <> ''"}, {"pull_comments", "id <> ''"}, {"pull_reviews", "id <> ''"}, {"pull_people", "pull_id <> ''"}, {"pull_revisions", "pull_id <> ''"}, {"pull_counters", "repo_id <> ''"}} {
		var rows, acme int
		if err := g.eng.Database().QueryRow(t.Context(), `SELECT count(*), COALESCE(SUM(CASE WHEN base_id = ? THEN 1 ELSE 0 END), 0) FROM `+c.table+` WHERE `+c.where, string(g.scope["acme"].ID())).Scan(&rows, &acme); err != nil {
			t.Fatal(err)
		}
		if acme == 0 || acme >= rows {
			t.Errorf("%s: %d rows, %d acme's: the rows do not carry two Organizations", c.table, rows, acme)
		}
	}

	// B closes and merges its own; closing in B leaves A's open, and the number of B's next pull request is B's own.
	g.mustAs(t, "bravo", "PATCH", repo+"/pulls/2", `{"state":"closed"}`)
	if body := g.mustAs(t, "bravo", "GET", repo+"/pulls/2", ""); !strings.Contains(body, `"state":"closed"`) {
		t.Errorf("bravo's closed pull request: %s", body)
	}
	if body := g.mustAs(t, "acme", "GET", repo+"/pulls/1", ""); !strings.Contains(body, `"state":"open"`) {
		t.Errorf("acme's pull request after bravo closed its own: %s", body)
	}
	g.mustAs(t, "acme", "DELETE", repo+"/pulls/1/comments/"+acmeComment, "")
	if body := g.mustAs(t, "bravo", "GET", repo+"/pulls/1/conversation", ""); !strings.Contains(body, "comment of bravo") {
		t.Errorf("bravo's comment after acme deleted its own: %s", body)
	}
	// B merges its own (with no required check) and the merge lands in B's repository only.
	g.mustAs(t, "bravo", "PUT", repo+"/merge-rules", `{"rules":[{"pattern":"main","required_checks":[]}]}`)
	code, body = g.as(t, "bravo", "POST", repo+"/pulls/1/merge", `{"method":"squash"}`)
	if code != 200 || !strings.Contains(body, `"state":"merged"`) {
		t.Fatalf("bravo merging its own pull request: %d %s", code, body)
	}
	if body := g.mustAs(t, "acme", "GET", repo+"/pulls/1", ""); !strings.Contains(body, `"state":"open"`) || strings.Contains(body, "merged_by") && strings.Contains(body, `"merged_by":"`) {
		t.Errorf("acme's pull request after bravo merged its own: %s", body)
	}
	if body := g.mustAs(t, "acme", "GET", repo+"/pulls?state=merged", ""); !strings.Contains(body, `"total":0`) {
		t.Errorf("acme's merged list: %s", body)
	}
	// The inbox: the same reviewer (ada, who is signed in in both) is asked to review a pull request of someone else in
	// each Organization, so only the Organization predicate keeps one's inbox from showing the other's.
	for _, base := range []string{"acme", "bravo"} {
		id, err := g.eng.ForgeRows().RepositoryIDByPath(g.scope[base], "ops/web")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := g.eng.PullRows().CreatePull(g.scope[base], store.PullNew{ID: "pul_inbox_" + base, RepoID: id, Author: "zed", Title: "INBOX-" + strings.ToUpper(base), SourceBranch: "x", TargetBranch: "main", Labels: "[]",
			Reviewers: []string{"ada"}}, 1); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ mine, other string }{{"acme", "BRAVO"}, {"bravo", "ACME"}} {
		body := g.mustAs(t, c.mine, "GET", "/api/v1/pulls/inbox", "")
		if !strings.Contains(body, "INBOX-"+strings.ToUpper(c.mine)) || strings.Contains(body, "INBOX-"+c.other) {
			t.Errorf("%s's inbox: %s", c.mine, body)
		}
		// The dashboard's list of open pull requests across Repositories (view=all) stays inside the Organization too.
		body = g.mustAs(t, c.mine, "GET", "/api/v1/pulls/inbox?view=all", "")
		if !strings.Contains(body, "INBOX-"+strings.ToUpper(c.mine)) || strings.Contains(body, "INBOX-"+c.other) {
			t.Errorf("%s's open pull requests: %s", c.mine, body)
		}
		// A hosted repository that has never had a Flight is a valid name for the filter, and the list pages inside it.
		body = g.mustAs(t, c.mine, "GET", "/api/v1/pulls/inbox?view=all&project=ops/web", "")
		if !strings.Contains(body, "INBOX-"+strings.ToUpper(c.mine)) || strings.Contains(body, "INBOX-"+c.other) {
			t.Errorf("%s's open pull requests of ops/web: %s", c.mine, body)
		}
	}
}

// The gate that decides whether a pipeline of a pull request may start fails closed: from a context with no Organization
// (the project poller's) it works for the Organization the server runs on, and a hosted repository's pull request it
// cannot read is one that waits.
func TestForkGateFailsClosedAndWorksWithoutAnOrganizationInTheContext(t *testing.T) {
	g := newWallGit(t)
	f, sc := g.eng.ForgeRows(), g.eng.LiveScope()
	addr := g.srv.URL + "/git/ops/web.git"
	con, err := f.ConnectionByName(sc, "launchway")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: "rep_l", ConnectionID: con.ID, Home: "ops", Name: "web", Path: "ops/web", DefaultBranch: "main", Visibility: "private", CloneHTTPS: addr, CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.CreateRepository(sc, store.RepositoryRow{ID: "rep_fork", ConnectionID: con.ID, Home: "bob", Name: "web", Path: "bob/web", DefaultBranch: "main", Visibility: "private", CreatedAt: 1, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	p := g.eng.PullRows()
	if _, _, err := p.CreatePull(sc, store.PullNew{ID: "pul_1", RepoID: "rep_l", Author: "ada", Title: "own", SourceBranch: "a", TargetBranch: "main", Labels: "[]"}, 1); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.CreatePull(sc, store.PullNew{ID: "pul_2", RepoID: "rep_l", SourceRepo: "rep_fork", Author: "mallory", Title: "from a fork", SourceBranch: "a", TargetBranch: "main", Labels: "[]"}, 1); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background() // no Organization, as the poller's
	if v := g.api.forkGate(ctx, "", addr, 1, ""); v.Fork || v.Wait != "" {
		t.Errorf("a pull request of the repository itself: %+v", v)
	}
	if v := g.api.forkGate(ctx, "", addr, 2, ""); !v.Fork || v.Wait == "" {
		t.Errorf("a pull request from a fork by someone with nothing merged: %+v", v)
	}
	// A hosted repository's pull request that cannot be read (there is none of that number) waits.
	if v := g.api.forkGate(ctx, "", addr, 99, ""); !v.Fork || v.Wait == "" {
		t.Errorf("an unreadable pull request ran: %+v", v)
	}
	// An address that is not a hosted repository is not a fork's.
	if v := g.api.forkGate(ctx, "", "https://example.org/other/repo.git", 1, ""); v.Fork || v.Wait != "" {
		t.Errorf("a repository this server does not host: %+v", v)
	}
}
