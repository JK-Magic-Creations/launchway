package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

const commitsOf = "/repositories/payments/commits"

// The files of an empty repository are committed through the API of the real server, by the server's own Git, as any push would bring them: the
// first commit makes the default branch, the next goes to a new branch with a pull request, a real Git client clones both, the push record is on
// the trail, and the pipeline linked to the repository starts a Flight at the commit, as the member the token belongs to.
func TestFilesAreCommittedThroughTheServerAndFollowedAsAPushIs(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	w.makePipelines(t, "payments", "linked")
	status, first := w.api(t, http.MethodPut, commitsOf, `{"branch":"main","title":"Begin","body":"With two files.","changes":[{"action":"add","path":"src/a.txt","text":"one\n"},{"action":"add","path":"b.txt","text":"b\n"}]}`)
	if status != http.StatusCreated || first["parent"] != nil || first["branch"] != "main" {
		t.Fatalf("the first commit: %d %v", status, first)
	}
	root := text(first["commit"])
	if f := w.waitForNumber(t, "linked", 1); f.Trigger == nil || f.Trigger.Commit != root {
		t.Fatalf("the Flight of the first commit: %+v %+v", f, f.Trigger)
	}
	tip := w.commitWithPull(t, root)
	f := w.waitForNumber(t, "linked", 2)
	if f.Trigger == nil || f.Trigger.Commit != tip || f.Ref != "topic" {
		t.Errorf("the Flight of the second commit: %+v %+v", f, f.Trigger)
	}

	dir := t.TempDir()
	w.must(t, dir, w.owner.Text, "clone", "-q", "-b", "topic", w.url("acme", "payments"), "copy")
	log := w.must(t, dir+"/copy", "", "log", "--format=%H %an <%ae> %cn %s")
	if lines := strings.Split(log, "\n"); len(lines) != 2 || !strings.HasPrefix(lines[0], tip+" ") || !strings.Contains(lines[0], "@users.noreply.") || !strings.HasSuffix(lines[0], "Change a") {
		t.Errorf("the history a client reads:\n%s", log)
	}
	if files := w.must(t, dir+"/copy", "", "ls-files"); files != "c.txt\nsrc/a.txt" {
		t.Errorf("the files a client reads: %q", files)
	}
	w.must(t, dir+"/copy", "", "fsck", "--strict")
	w.auditEntries(t, string(gitmodule.KindPushRefUpdated), 2)
}

// commitWithPull commits to the new branch topic, made from root, with a pull request to main, sends the same request again and returns the commit.
func (w *gitTokenWorld) commitWithPull(t *testing.T, root string) string {
	t.Helper()
	change := fmt.Sprintf(`{"branch":"main","new_branch":"topic","base":%q,"title":"Change a","changes":[{"action":"update","path":"src/a.txt","text":"two\n"},{"action":"rename","from":"b.txt","path":"c.txt"}],"pull_request":{"target_branch":"main"}}`, root)
	status, made := w.api(t, http.MethodPut, commitsOf, change)
	if status != http.StatusCreated || made["parent"] != root || num(obj(made["pull_request"])["number"]) != 1 {
		t.Fatalf("the commit on a new branch: %d %v", status, made)
	}
	tip := text(made["commit"])
	if status, pull := w.api(t, http.MethodGet, "/repositories/payments/pulls/1", ""); status != http.StatusOK || pull["head"] != tip || pull["base"] != root {
		t.Errorf("the pull request: %d %v", status, pull)
	}
	if status, again := w.api(t, http.MethodPut, commitsOf, change); status != http.StatusOK || again["commit"] != tip || !is(again["repeated"], true) {
		t.Errorf("the same request again: %d %v", status, again)
	}
	return tip
}

// A file that changed since it was read is a conflict that names it, a branch that moved elsewhere takes the commit and says so, and one who may
// read and not push is refused.
func TestASaveOverTheServerSaysWhatChangedAndIsHeldToTheRightToPush(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, first := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	p.add("a.txt", "a\n")
	p.push("main")
	save := func(token, path string) (int, map[string]any) {
		return w.callAs(t, token, http.MethodPut, "/v1/organizations/acme/git"+commitsOf,
			fmt.Sprintf(`{"branch":"main","base":%q,"title":"Save","changes":[{"action":"add","path":%q,"text":"mine\n"}]}`, first, path), "")
	}
	if status, body := save(w.owner.Text, "a.txt"); status != http.StatusConflict || !strings.Contains(fmt.Sprint(body["violations"]), "a.txt") {
		t.Errorf("a file added meanwhile: %d %v", status, body)
	}
	if status, body := save(w.owner.Text, "n.txt"); status != http.StatusCreated || !is(body["base_moved"], true) {
		t.Errorf("a file nobody touched: %d %v", status, body)
	}
	if status, _ := save(w.viewer.Text, "v.txt"); status != http.StatusForbidden && status != http.StatusNotFound {
		t.Errorf("a viewer's save: %d", status)
	}
}

// An agent finds the operation among the tools of the server.
func TestTheCommitOfFilesIsATool(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	_, list := r.rpc(alice, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, "MCP-Protocol-Version", "2025-06-18")
	tools, ok := obj(list["result"])["tools"].([]any)
	if !ok || !slices.ContainsFunc(tools, func(x any) bool { return text(obj(x)["name"]) == "git_commit_files" }) {
		t.Errorf("git_commit_files is not among %d tools", len(tools))
	}
}
