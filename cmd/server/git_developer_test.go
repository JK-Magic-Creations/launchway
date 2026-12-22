package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// teammate is a member the Owner of acme invited, in a browser of their own, with a token of their role.
type teammate struct {
	*ownerSession
	id, token string
}

// joins has the Owner invite a person in a role, who accepts and makes a token of that role.
func (w *gitTokenWorld) joins(t *testing.T, name, role string) *teammate {
	t.Helper()
	w.session.stepUp(t, w.r)
	status, body := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme/invitations", map[string]string{"name": name, "role": role})
	var issued access.IssuedMemberInvitation
	if err := json.Unmarshal(body, &issued); status != http.StatusCreated || err != nil {
		t.Fatalf("invite a %s: %d %s", role, status, body)
	}
	m := &teammate{ownerSession: whoAccepts(t, w.r, issued.Link)}
	status, body = w.r.browse(m.cookies, "GET", "/v1/access/member/me", nil)
	var me access.MemberMe
	if err := json.Unmarshal(body, &me); status != http.StatusOK || err != nil || me.Role != role {
		t.Fatalf("the member who joined as a %s: %d %s", role, status, body)
	}
	m.id = me.Member.String()
	m.stepUp(t, w.r)
	status, body = w.r.browse(m.cookies, "POST", "/v1/organizations/acme/tokens", map[string]any{"name": "laptop", "role": role})
	var made struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &made); status != http.StatusCreated || err != nil || made.Token == "" {
		t.Fatalf("the token of a %s: %d", role, status)
	}
	m.token = made.Token
	return m
}

// setDefaultPush sets who may push to the default branch, in the browser of the one given.
func (w *gitTokenWorld) setDefaultPush(t *testing.T, by *ownerSession, repository, push string) int {
	t.Helper()
	by.stepUp(t, w.r)
	path := "/v1/organizations/acme/git/repositories/" + repository
	_, before := w.api(t, http.MethodGet, "/repositories/"+repository, "")
	req := fmt.Sprintf(`{"push":%q}`, push)
	etag := w.etagOf(t, path)
	status, body := w.r.browse(by.cookies, "PUT", path+"/default-branch-push", json.RawMessage(req), "If-Match", etag, "Idempotency-Key", uuid.NewString())
	if status == http.StatusOK && !strings.Contains(string(body), fmt.Sprintf(`"default_branch_push":%q`, push)) {
		t.Errorf("the repository after the change from %v: %s", before["default_branch_push"], body)
	}
	return status
}

func (w *gitTokenWorld) etagOf(t *testing.T, path string) string {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.base+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return res.Header.Get("ETag")
}

func (w *gitTokenWorld) saveAs(t *testing.T, token, body string) (int, map[string]any) {
	t.Helper()
	return w.callAs(t, token, http.MethodPut, "/v1/organizations/acme/git"+commitsOf, body, uuid.NewString())
}

// A developer an Owner invited works as a teammate: they push a branch, save from the browser and open a pull request, and the default
// branch is not theirs over the Git door or by a save, with words that say what to do instead. A maintainer moves it. An Owner, and nobody
// else, opens it to everyone who may push, and it is then the developer's too.
func TestADeveloperPushesBranchesAndTheDefaultBranchIsTheMaintainers(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	local, first := w.local(t)
	remote := w.url("acme", "payments")
	dev, lead := w.joins(t, "Dana Example", access.RoleDeveloper), w.joins(t, "Morgan Example", access.RoleMaintainer)

	w.refusedDefault(t, local, dev.token, "an empty repository")
	w.must(t, local, lead.token, "push", remote, "HEAD:main")
	w.must(t, local, dev.token, "push", remote, "HEAD:refs/heads/topic")
	w.commitMore(t, local, "second")
	w.refusedDefault(t, local, dev.token, "a repository with commits")
	if out, err := w.git(t, local, dev.token, "push", remote, "HEAD:topic", "HEAD:main"); err == nil {
		t.Errorf("a push of a branch and the default one: %s", out)
	}
	if out, err := w.git(t, local, dev.token, "push", remote, ":main"); err == nil {
		t.Errorf("a developer deleted the default branch: %s", out)
	}

	save := func(branch, more string) string {
		return fmt.Sprintf(`{"branch":"main",%s"base":%q,"title":"Add a file","changes":[{"action":"add","path":%q,"text":"new\n"}]%s}`, branch, first, uuid.NewString()+".txt", more)
	}
	if status, body := w.saveAs(t, dev.token, save("", "")); status != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["detail"]), "it is the default branch") {
		t.Errorf("a developer's save to the default branch: %d %v", status, body)
	}
	if status, body := w.saveAs(t, dev.token, save(`"new_branch":"idea",`, `,"pull_request":{"target_branch":"main"}`)); status != http.StatusCreated || num(obj(body["pull_request"])["number"]) != 1 {
		t.Errorf("a developer's save to a branch with a pull request: %d %v", status, body)
	}
	if status, body := w.saveAs(t, lead.token, save("", "")); status != http.StatusCreated {
		t.Errorf("a maintainer's save to the default branch: %d %v", status, body)
	}
	w.must(t, local, lead.token, "fetch", "-q", remote, "main")
	w.must(t, local, "", "reset", "-q", "--hard", "FETCH_HEAD")
	w.commitMore(t, local, "third")
	w.opensAndRestricts(t, local, dev, lead)
}

// refusedDefault pushes to the default branch as someone who may not, and expects the words and that nothing moved.
func (w *gitTokenWorld) refusedDefault(t *testing.T, local, token, what string) {
	t.Helper()
	before := w.remoteRef(t, local, "payments", "refs/heads/main")
	out, err := w.git(t, local, token, "push", w.url("acme", "payments"), "HEAD:main")
	if err == nil || !strings.Contains(out, "it is the default branch") || !strings.Contains(out, "open a pull request") {
		t.Errorf("%s: a developer's push to the default branch: %v\n%s", what, err, out)
	}
	if got := w.remoteRef(t, local, "payments", "refs/heads/main"); got != before {
		t.Errorf("%s: main moved from %q to %q", what, before, got)
	}
}

// opensAndRestricts has everyone try to open the default branch, and pushes as the developer while it is open and after.
func (w *gitTokenWorld) opensAndRestricts(t *testing.T, local string, dev, lead *teammate) {
	t.Helper()
	remote := w.url("acme", "payments")
	for who, by := range map[string]*ownerSession{"a developer": dev.ownerSession, "a maintainer": lead.ownerSession} {
		if status := w.setDefaultPush(t, by, "payments", "open"); status != http.StatusForbidden && status != http.StatusNotFound {
			t.Errorf("%s opened the default branch: %d", who, status)
		}
	}
	if status := w.setDefaultPush(t, w.session, "payments", "open"); status != http.StatusOK {
		t.Fatalf("an Owner opens the default branch: %d", status)
	}
	w.must(t, local, dev.token, "push", remote, "HEAD:main")
	if status := w.setDefaultPush(t, w.session, "payments", "restricted"); status != http.StatusOK {
		t.Fatalf("an Owner restricts the default branch: %d", status)
	}
	w.commitMore(t, local, "fourth")
	w.refusedDefault(t, local, dev.token, "restricted again")
	w.auditEntries(t, string(gitmodule.KindDefaultPushChanged), 2)
}

// A developer manages nothing: no role, no invitation, no rule of refs, no setting and no grant of a secret. Made a viewer, they push no more
// within two seconds, with the token they made as a developer too.
func TestADeveloperManagesNothingAndADemotionEndsTheirPush(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	local, _ := w.local(t)
	remote := w.url("acme", "payments")
	dev := w.joins(t, "Dana Example", access.RoleDeveloper)
	w.must(t, local, dev.token, "push", remote, "HEAD:refs/heads/topic")
	dev.stepUp(t, w.r)
	org := "/v1/organizations/acme"
	for what, c := range map[string]struct {
		method, path string
		body         string
	}{
		"make themselves an Owner":     {"PUT", org + "/members/" + dev.id + "/role", `{"role":"owner"}`},
		"make themselves a maintainer": {"PUT", org + "/members/" + dev.id + "/role", `{"role":"maintainer"}`},
		"invite":                       {"POST", org + "/invitations", `{"name":"Lee","role":"viewer"}`},
		"make a rule of refs":          {"POST", org + "/git/repositories/payments/ref-rules", string(wholeRule(`{"pattern":"refs/heads/x"}`))},
		"name another default branch":  {"PATCH", org + "/git/repositories/payments", `{"default_branch":"topic"}`},
		"make a token beyond the role": {"POST", org + "/tokens", `{"name":"big","role":"maintainer"}`},
		"delete the repository":        {"DELETE", org + "/git/repositories/payments", ""},
	} {
		var body any
		if c.body != "" {
			body = json.RawMessage(c.body)
		}
		if status, got := w.r.browse(dev.cookies, c.method, c.path, body, "If-Match", "*", "Idempotency-Key", uuid.NewString()); status < 400 || status == http.StatusMethodNotAllowed {
			t.Errorf("a developer may %s: %d %s", what, status, got)
		}
	}
	w.session.stepUp(t, w.r)
	if status, body := w.r.browse(w.session.cookies, "PUT", org+"/members/"+dev.id+"/role", map[string]string{"role": access.RoleViewer}); status >= 300 {
		t.Fatalf("make the developer a viewer: %d %s", status, body)
	}
	w.commitMore(t, local, "second")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	ended := false
	if err := wait.Every(ctx, 100*time.Millisecond, func(ctx context.Context) {
		if _, err := w.gitIn(ctx, local, dev.token, "push", remote, "HEAD:refs/heads/late-"+uuid.NewString()); err != nil {
			ended = true
			cancel()
		}
	}); err != nil && !ended {
		t.Fatalf("a viewer pushes with the token they made as a developer: %v", err)
	}
}

// defaultDenied is an Authorizer that lets every caller do everything but push to the default branch.
type defaultDenied struct{}

func (defaultDenied) Authorize(_ context.Context, req api.AuthzRequest) error {
	if req.Permission == "git.push_default" {
		return api.ErrDenied
	}
	return nil
}

func (d defaultDenied) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return d.Authorize(ctx, req)
}

// The default branch is held over SSH as it is over HTTPS: one judge answers for both.
func TestTheDefaultBranchIsHeldOverSSH(t *testing.T) {
	w := startSSHWorldWith(t, new(atomic.Bool), defaultDenied{})
	w.waitRepository()
	work := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	s := &sshTour{t: t, w: w, work: work, remote: w.url("acme/payments.git")}
	s.must("init")
	s.must("commit", "--allow-empty", "-m", "first")
	s.refused("a push to the default branch", []string{s.remote, "HEAD:refs/heads/main"}, "it is the default branch", "open a pull request")
	s.must("push", s.remote, "HEAD:refs/heads/topic")
}
