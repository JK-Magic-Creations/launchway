package main

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// A pull request goes its whole way over the API and a real repository: a developer opens it and may not merge it into the default branch, a
// maintainer approves the commit, the developer merges it, and the branch is gone. The last time all of it is asked of a server with no disk,
// which has its cell's Git server put the merge together and publish it.
func TestAPullRequestIsReviewedMergedAndItsBranchDeleted(t *testing.T) {
	for name, method := range map[string]string{"merge": "merge", "squash": "squash", "rebase": "rebase", "through a cell peer": "squash"} {
		t.Run(name, func(t *testing.T) {
			peers := freeAddress(t)
			w := newGitTokenWorldWith(t, publicGitURL, "-git-peer-listen", peers)
			w.repository(t, "payments", gitmodule.Private)
			local, _ := w.local(t)
			remote := w.url("acme", "payments")
			dev, lead := w.joins(t, "Dana Example", access.RoleDeveloper), w.joins(t, "Morgan Example", access.RoleMaintainer)
			w.must(t, local, lead.token, "push", remote, "HEAD:main")
			w.must(t, local, "", "checkout", "-q", "-b", "topic")
			head := w.commit(t, local, "Add a budget", map[string]string{"budget.txt": "one\n"})
			w.must(t, local, dev.token, "push", remote, "HEAD:refs/heads/topic")

			if name == "through a cell peer" {
				bare := w.ordinaryServer(t, wiring{}, io.Discard, "-git-role-address", peers)
				w.base, w.client = bare.base, bare.client
			}

			call := func(who *teammate, verb, path, body string, want int) map[string]any {
				t.Helper()
				status, got := w.callAs(t, who.token, verb, "/v1/organizations/acme/git/repositories/payments/pulls"+path, body, uuid.NewString())
				if status != want {
					t.Fatalf("%s %s: %d %v, want %d", verb, path, status, got, want)
				}
				return got
			}
			state := func(who *teammate) string {
				t.Helper()
				got := call(who, "GET", "/1/mergeability", "", http.StatusOK)
				return fmt.Sprint(got["state"], " ", got["can_merge"], " ", got["checks_judged"])
			}
			call(dev, "POST", "", `{"title":"Add a budget","source_branch":"topic","target_branch":"main"}`, http.StatusCreated)
			merge := fmt.Sprintf(`{"head":%q,"method":%q,"delete_branch":true}`, head, method)
			if got := state(dev); got != "waiting false false" {
				t.Errorf("before the approval: %s", got)
			}
			if got := call(dev, "PUT", "/1/merge", merge, http.StatusConflict); !strings.Contains(fmt.Sprint(got["detail"]), "only maintainers and Owners") {
				t.Errorf("the refusal: %v", got)
			}
			call(lead, "POST", "/1/reviews", fmt.Sprintf(`{"verdict":"approve","head":%q}`, head), http.StatusCreated)
			if got := state(dev); got != "ready true false" {
				t.Errorf("after the approval: %s", got)
			}
			merged := call(dev, "PUT", "/1/merge", merge, http.StatusOK)
			commit := fmt.Sprint(merged["commit"])
			if fmt.Sprint(merged["branch_deleted"]) != "true" || obj(merged["pull_request"])["state"] != "merged" || !strings.HasPrefix(w.remoteRef(t, local, "payments", "refs/heads/main"), commit) {
				t.Errorf("merged: %v", merged)
			}
			if at := w.remoteRef(t, local, "payments", "refs/heads/topic"); at != "" {
				t.Errorf("the branch is still at %s", at)
			}
			w.must(t, local, dev.token, "fetch", "-q", remote, "main")
			if got := w.must(t, local, "", "show", "FETCH_HEAD:budget.txt"); strings.TrimSpace(got) != "one" {
				t.Errorf("the file on the target: %q", got)
			}
			w.auditEntries(t, string(gitmodule.KindPullMerged), 1)
			call(dev, "PUT", "/1/merge", merge, http.StatusConflict)
		})
	}
}
