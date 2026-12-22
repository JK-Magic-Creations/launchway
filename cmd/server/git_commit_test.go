package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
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

// The body of a request takes as long as its sender makes it take. A token that is revoked meanwhile, a member who is removed, a role
// that is lowered and a repository that is archived each end the commit: the rest of the body arrives, and no branch moves.
func TestACommitWhoseBodyIsHeldBackIsHeldToWhatItsCallerMayDoAtItsEnd(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, first := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	revoked := w.mint(t, w.acme, access.RoleOwner)
	// A body that is held back costs a caller who may still commit nothing.
	status, made := w.commitHeldBack(t, withToken(revoked.Text), "first.txt", first, func() {})
	if status != http.StatusCreated {
		t.Fatalf("a commit whose body was held back: %d %v", status, made)
	}
	removed, alsoRemoved, lowered := w.colleague(t, "Sam Example"), w.colleague(t, "Ada Example"), w.colleague(t, "Kim Example")
	owner := w.session.cookies
	for _, c := range []struct {
		name string
		as   func(req *http.Request)
		end  func()
		want int
	}{
		{"the token is revoked", withToken(revoked.Text), func() { w.revoke(t, revoked.ID) }, http.StatusNotFound},
		{"the member is removed", removed.o.signs, func() {
			if status, body := w.r.browse(owner, "DELETE", removed.address, nil); status != http.StatusNoContent {
				t.Errorf("remove the member: %d %s", status, body)
			}
		}, http.StatusUnauthorized}, // their session ended with them
		{"the role is lowered", lowered.o.signs, func() {
			if status, body := w.r.browse(owner, "PUT", lowered.address+"/role", map[string]string{"role": "viewer"}); status >= 300 {
				t.Errorf("lower the role: %d %s", status, body)
			}
		}, http.StatusNotFound},
		{"the member is removed, by their token", withToken(alsoRemoved.token), func() {
			if status, body := w.r.browse(owner, "DELETE", alsoRemoved.address, nil); status != http.StatusNoContent {
				t.Errorf("remove the member: %d %s", status, body)
			}
		}, http.StatusNotFound},
		{"the repository is archived", withToken(w.owner.Text), func() { w.archive(t, "payments") }, http.StatusConflict},
	} {
		if status, body := w.commitHeldBack(t, c.as, strings.ReplaceAll(c.name, " ", "-"), first, c.end); status != c.want {
			t.Errorf("%s: %d %v, want %d", c.name, status, body, c.want)
		}
	}
	// Lowering a role ends the tokens of the member, so the door knows none of them any more.
	late := fmt.Sprintf(`{"branch":"main","base":%q,"title":"Late","changes":[{"action":"add","path":"late.txt","text":"late\n"}]}`, first)
	if status, _, body := w.r.call(http.MethodPut, "/v1/organizations/acme/git"+commitsOf, lowered.token, late); status != http.StatusUnauthorized {
		t.Errorf("the token of one whose role was lowered: %d %s", status, body)
	}
	if got := w.remoteRef(t, dir, "payments", "refs/heads/main"); !strings.HasPrefix(got, text(made["commit"])) {
		t.Errorf("main moved to %s", got)
	}
}

// A session that ends while its commit is under way, once the first unit let go of it, makes no commit: the sign-out was answered before Git was
// asked, so the branch stays where it was.
func TestACommitWhoseSessionEndedBeforeGitIsAskedMovesNoBranch(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, first := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	path := "/v1/organizations/acme/git" + commitsOf
	save := func(file string) (int, []byte) {
		body := fmt.Sprintf(`{"branch":"main","base":%q,"title":"Late","changes":[{"action":"add","path":%q,"text":"late\n"}]}`, first, file)
		return w.r.browse(maps.Clone(w.session.cookies), http.MethodPut, path, json.RawMessage(body), "Idempotency-Key", uuid.NewString())
	}
	asked := 0
	count := func() { asked++ }
	w.recheck.before.Store(&count)
	if status, body := save("kept.txt"); status != http.StatusCreated {
		t.Fatalf("a commit by the session: %d %s", status, body)
	}
	if asked != 2 {
		t.Fatalf("the session was asked for %d times, want once after the body and once before Git", asked)
	}
	before, times := w.remoteRef(t, dir, "payments", "refs/heads/main"), 0
	end := func() {
		if times++; times == 2 {
			if status, body := w.r.browse(maps.Clone(w.session.cookies), http.MethodPost, "/v1/access/member/sign-out", map[string]any{}); status != http.StatusNoContent {
				t.Errorf("sign out: %d %s", status, body)
			}
		}
	}
	w.recheck.before.Store(&end)
	if status, body := save("late.txt"); status != http.StatusUnauthorized {
		t.Errorf("a commit whose session ended: %d %s", status, body)
	}
	w.recheck.before.Store(nil)
	if after := w.remoteRef(t, dir, "payments", "refs/heads/main"); after != before {
		t.Errorf("main moved from %s to %s", before, after)
	}
}

func withToken(token string) func(req *http.Request) {
	return func(req *http.Request) { req.Header.Set("Authorization", "Bearer "+token) }
}

// signs makes the request one of the person's browser.
func (o *ownerSession) signs(req *http.Request) {
	req.Header.Set("Origin", publicOrigin)
	req.Header.Set(access.CSRFHeader, "1")
	for name, value := range o.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
}

// colleague is another Owner of acme, with a browser that is signed in and a token of the role owner.
type colleague struct {
	o       *ownerSession
	member  uuid.UUID
	address string // of the member, in the API
	token   string
}

func (w *gitTokenWorld) colleague(t *testing.T, name string) colleague {
	t.Helper()
	w.session.stepUp(t, w.r)
	o, me := w.r.invited(t, w.session.cookies, "acme", name, "owner")
	o.stepUp(t, w.r)
	status, body := w.r.browse(o.cookies, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "tool", "role": "owner"})
	var made access.CreatedToken
	if err := json.Unmarshal(body, &made); status != http.StatusCreated || err != nil {
		t.Fatalf("make a token: %d %s", status, body)
	}
	return colleague{o: o, member: me.Member, address: "/v1/organizations/acme/members/" + me.Member.String(), token: made.Token}
}

// commitHeldBack is sendHeldBack for a commit of files.
func (w *gitTokenWorld) commitHeldBack(t *testing.T, as func(req *http.Request), file, base string, between func()) (int, map[string]any) {
	t.Helper()
	body := fmt.Sprintf(`{"branch":"main","base":%q,"title":"Late","changes":[{"action":"add","path":%q,"text":"late\n"}]}`, base, file)
	return w.sendHeldBack(t, as, http.MethodPut, "/v1/organizations/acme/git"+commitsOf, body, between)
}

// sendHeldBack sends the first half of the body of a request to an operation that the world watches, runs between once the server has let the
// caller in, and sends the rest.
func (w *gitTokenWorld) sendHeldBack(t *testing.T, as func(req *http.Request), method, path, body string, between func()) (int, map[string]any) {
	t.Helper()
	for len(w.rights.asked) > 0 {
		<-w.rights.asked
	}
	rest, send := io.Pipe()
	req, err := http.NewRequestWithContext(t.Context(), method, w.base+path, rest)
	if err != nil {
		t.Fatal(err)
	}
	as(req)
	req.Header.Set("Content-Type", "application/json")
	sent := make(chan error, 1)
	go func() {
		_, werr := io.WriteString(send, body[:len(body)/2])
		<-w.rights.asked
		between()
		_, rerr := io.WriteString(send, body[len(body)/2:])
		sent <- errors.Join(werr, rerr, send.Close())
	}()
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	derr := json.NewDecoder(res.Body).Decode(&out)
	if err = errors.Join(derr, res.Body.Close(), <-sent); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, out
}

func (w *gitTokenWorld) revoke(t *testing.T, token uuid.UUID) {
	t.Helper()
	if err := wall.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), w.acme, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.svc.RevokeToken(ctx, tx, w.acme, token, access.RevokedByMaker)
	}); err != nil {
		t.Errorf("revoke the token: %v", err)
	}
}

func (w *gitTokenWorld) archive(t *testing.T, name string) {
	t.Helper()
	url := w.base + "/v1/organizations/acme/git/repositories/" + name
	var etag string
	for _, c := range []struct{ method, body string }{{http.MethodGet, ""}, {http.MethodPatch, `{"archived":true}`}} {
		req, err := http.NewRequestWithContext(t.Context(), c.method, url, strings.NewReader(c.body))
		if err != nil {
			t.Error(err)
			return
		}
		req.Header.Set("Authorization", "Bearer "+w.owner.Text)
		if c.body != "" {
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("If-Match", etag)
			req.Header.Set("Idempotency-Key", uuid.NewString())
		}
		res, err := w.client.Do(t.Context(), req)
		if err != nil {
			t.Error(err)
			return
		}
		if etag = res.Header.Get("ETag"); res.StatusCode != http.StatusOK || res.Body.Close() != nil {
			t.Errorf("%s: %d", c.method, res.StatusCode)
		}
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
