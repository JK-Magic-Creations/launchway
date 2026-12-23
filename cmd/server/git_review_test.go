package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
)

// viewedOf is what each changed file of the pull request 1 is to the Owner.
func (w *gitTokenWorld) viewedOf(t *testing.T) map[string]string {
	t.Helper()
	status, body := w.api(t, http.MethodGet, "/repositories/payments/pulls/1/files", "")
	if status != http.StatusOK {
		t.Fatalf("the files: %d %v", status, body)
	}
	out := map[string]string{}
	for _, f := range itemsOf3(t, body, "files") {
		out[text(obj(f)["path"])] = text(obj(f)["viewed"])
	}
	return out
}

// threadIsAt waits until the one thread of the pull request 1 was looked for at the commit and found on the line. It reads the table and not the
// API, which limits how often one holder may ask, and then asks the API once.
func (w *gitTokenWorld) threadIsAt(t *testing.T, commit string, line int) {
	t.Helper()
	const pull = "/repositories/payments/pulls/1"
	_, made := w.api(t, http.MethodGet, pull, "")
	id, err := uuid.Parse(text(made["id"]))
	if err != nil {
		t.Fatalf("the pull request: %v", made)
	}
	eventually(t, "the comment to be looked for after the push", func() bool {
		var threads []gitdb.GitPullThread
		testlib.AsOwner(t, w.dbURL, func(ctx context.Context, tx data.DBTX) error {
			org := w.acme.Organization().ID()
			if berr := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); berr != nil {
				return berr
			}
			var qerr error
			threads, qerr = gitdb.New(tx).ListPullThreads(ctx, gitdb.ListPullThreadsParams{OrgID: org, PullRequestID: id, PageSize: 10})
			return qerr
		})
		return len(threads) == 1 && threads[0].SeenCommit == commit
	})
	_, body := w.api(t, http.MethodGet, pull+"/threads", "")
	now := obj(obj(itemsOf3(t, body, "items")[0])["now"])
	if now["state"] != "current" || now["commit"] != commit || num(now["line"]) != float64(line) {
		t.Fatalf("the comment is at %v, want line %d of %s", now, line, commit)
	}
}

// A comment on lines, read and followed by the server's own Git: a push that adds lines above moves it, the suggestion it holds is applied
// where the lines are then, as a commit a Git client clones and the trail records as a push, and the files the reader had viewed are viewed
// still but for the one that commit changed.
func TestASuggestionIsAppliedWhereItsLinesAreAfterAPush(t *testing.T) {
	const pull = "/repositories/payments/pulls/1"
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	commit := func(body string) string {
		t.Helper()
		status, made := w.api(t, http.MethodPut, commitsOf, body)
		if status != http.StatusCreated {
			t.Fatalf("the commit: %d %v", status, made)
		}
		return text(made["commit"])
	}
	root := commit(`{"branch":"main","title":"Begin","changes":[{"action":"add","path":"a.txt","text":"one\ntwo\nthree\n"}]}`)
	head := commit(fmt.Sprintf(`{"branch":"main","new_branch":"topic","base":%q,"title":"Change","changes":[{"action":"update","path":"a.txt","text":"one\nTWO\nthree\n"},{"action":"add","path":"b.txt","text":"b\n"}],"pull_request":{"target_branch":"main"}}`, root))
	status, started := w.api(t, http.MethodPost, pull+"/threads", fmt.Sprintf(`{"head":%q,"path":"a.txt","line":2,"body":"Better:\n`+"```suggestion\\n2\\n```"+`"}`, head))
	if status != http.StatusCreated {
		t.Fatalf("the comment: %d %v", status, started)
	}
	comment := text(obj(itemsOf3(t, started, "comments")[0])["id"])
	head = commit(fmt.Sprintf(`{"branch":"topic","base":%q,"title":"Above","changes":[{"action":"update","path":"a.txt","text":"zero\none\nTWO\nthree\n"}]}`, head))
	w.threadIsAt(t, head, 3)
	status, listed := w.api(t, http.MethodGet, pull+"/files", "")
	if status != http.StatusOK {
		t.Fatalf("the files: %d %v", status, listed)
	}
	for _, f := range itemsOf3(t, listed, "files") {
		mark := fmt.Sprintf(`{"path":%q,"change":%q,"viewed":true}`, obj(f)["path"], obj(f)["change"])
		if code, got := w.api(t, http.MethodPut, pull+"/viewed", mark); code != http.StatusOK {
			t.Fatalf("mark %s: %d %v", mark, code, got)
		}
	}
	status, made := w.api(t, http.MethodPut, pull+"/suggestions", fmt.Sprintf(`{"head":%q,"comments":[%q]}`, head, comment))
	if status != http.StatusCreated || made["parent"] != head || made["branch"] != "topic" {
		t.Fatalf("apply: %d %v", status, made)
	}
	dir := t.TempDir()
	w.must(t, dir, w.owner.Text, "clone", "-q", "-b", "topic", w.url("acme", "payments"), "copy")
	if got := w.must(t, dir+"/copy", "", "show", "HEAD:a.txt"); got != "zero\none\n2\nthree" {
		t.Errorf("the file a client reads: %q", got)
	}
	if got := w.must(t, dir+"/copy", "", "log", "-1", "--format=%H %s"); !strings.HasPrefix(got, text(made["commit"])+" Apply a suggestion") {
		t.Errorf("the commit a client reads: %s", got)
	}
	w.auditEntries(t, string(gitmodule.KindPushRefUpdated), 4)
	w.revisionsOf(t, 1, 3)
	if got := w.viewedOf(t); got["a.txt"] != "changed" || got["b.txt"] != "yes" {
		t.Errorf("what was viewed: %v", got)
	}
}
