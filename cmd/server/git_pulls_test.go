package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix/ledgerfixdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// pullHistory is a work directory whose branches are brought onto a repository's disk whole, for the tests of pull requests that read a
// real history.
type pullHistory struct {
	t   *testing.T
	bin string
	dir string
}

func newPullHistory(t *testing.T) *pullHistory {
	t.Helper()
	h := &pullHistory{t: t, bin: testlib.NeedTool(t, "git"), dir: t.TempDir()}
	h.git("init", "--quiet")
	return h
}

func (h *pullHistory) git(args ...string) string {
	h.t.Helper()
	cmd := exec.CommandContext(h.t.Context(), "/bin/true")
	cmd.Path, cmd.Args = h.bin, append([]string{h.bin, "-c", "user.name=Ann", "-c", "user.email=ann@example.invalid", "-c", "init.defaultBranch=main", "-c", "commit.gpgsign=false"}, args...)
	cmd.Dir = h.dir
	cmd.Env = append(testlib.Env(h.dir), "HOME="+h.dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		h.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commit writes the files, commits them and returns the commit.
func (h *pullHistory) commit(msg string, files map[string]string) string {
	h.t.Helper()
	for name, body := range files {
		writeFile(h.t, h.dir, name, body)
	}
	h.git("add", "-A")
	h.git("commit", "--quiet", "-m", msg)
	return h.git("rev-parse", "HEAD")
}

// branch starts a branch at the commit given and switches to it.
func (h *pullHistory) branch(name, at string) {
	h.t.Helper()
	h.git("checkout", "--quiet", "-B", name, at)
}

// pack is the history of the branches as a pack, with their refs, for Import.
func (h *pullHistory) pack(branches ...string) ([]role.ImportRef, []byte) {
	h.t.Helper()
	var refs []role.ImportRef
	var names strings.Builder
	for _, b := range branches {
		refs = append(refs, role.ImportRef{Name: "refs/heads/" + b, ID: h.git("rev-parse", "refs/heads/"+b)})
		names.WriteString("refs/heads/" + b + "\n")
	}
	cmd := exec.CommandContext(h.t.Context(), "/bin/true")
	cmd.Path, cmd.Args = h.bin, []string{h.bin, "pack-objects", "--revs", "--stdout"}
	cmd.Dir = h.dir
	cmd.Env = append(testlib.Env(h.dir), "HOME="+h.dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdin = strings.NewReader(names.String())
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		h.t.Fatal(err)
	}
	return refs, out.Bytes()
}

// pullWorldOnDisk is a repository named payments of Organization acme on a real disk, read by the role's own Git, with the history of the
// branches given brought onto it. limits tunes the bounds of the reads.
func pullWorldOnDisk(t *testing.T, h *pullHistory, limits role.BrowseLimits, branches ...string) (*diskWorld, uuid.UUID) {
	t.Helper()
	w := newDiskWorld(t, diskOptions{})
	id := w.create(t, "acme", "payments")
	if ok, failed := w.finished(t, 1); ok != 1 || failed != 0 {
		t.Fatalf("the jobs: %d succeeded, %d failed", ok, failed)
	}
	srv, err := role.NewServer(role.Config{Storage: w.storage, Authorizer: denyAll{}, Clock: gitDoorClock{}, Context: t.Context(), Limits: role.Limits{Browse: limits}})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.link.SetBrowser(srv); err != nil {
		t.Fatal(err)
	}
	refs, pack := h.pack(branches...)
	if _, err = w.storage.Import(t.Context(), w.a.Organization().ID(), id, role.ImportInput{Refs: refs, Head: "refs/heads/main", Pack: bytes.NewReader(pack)}); err != nil {
		t.Fatal(err)
	}
	return w, id
}

const (
	acmeOwners   = "# who owns what\nsrc/ @group:platform\ndocs/ @group:writers\n"
	greedyOwners = acmeOwners + "* @group:everyone\n"
)

// The files, the patch and the owners of a pull request, read from the repository on disk at the commits the pull request holds. The
// owners are the base commit's: a branch that rewrites the owners file to give itself every file changes no owner of its own pull request.
func TestThePullRequestFilesAndPatchAreReadFromTheRepositoryOnDisk(t *testing.T) {
	h := newPullHistory(t)
	base := h.commit("first", map[string]string{"README.md": "# payments\n", "src/a.go": "package a\n", ".launchway/owners": acmeOwners})
	h.branch("topic", base)
	h.commit("topic work", map[string]string{"src/a.go": "package a\n\nfunc A() {}\n", "docs/x.md": "# x\n", "notes.txt": "n\n", ".launchway/owners": greedyOwners})
	h.git("checkout", "--quiet", "main")
	w, _ := pullWorldOnDisk(t, h, role.BrowseLimits{}, "main", "topic")

	opened := w.call(t, "acme", "POST", "/repositories/payments/pulls", `{"title":"Add A","body":"Adds A.","source_branch":"topic","target_branch":"main"}`)
	if opened.status != 201 || opened.body["base"] != base {
		t.Fatalf("opened: %+v", opened)
	}
	files := w.call(t, "acme", "GET", "/repositories/payments/pulls/1/files", "")
	if files.status != 200 || truthy(files.body["files_truncated"]) {
		t.Fatalf("the files: %+v", files)
	}
	owned := map[string]string{}
	for _, f := range itemsOf2(t, files, "files") {
		o := object(t, f)
		owned[asText(o["path"])] = strings.Join(anyStrings(o["owners"]), ",")
	}
	want := map[string]string{"src/a.go": "group:platform", "docs/x.md": "group:writers", "notes.txt": "", ".launchway/owners": ""}
	if len(owned) != len(want) {
		t.Fatalf("the files: %v, want %v", owned, want)
	}
	for p, o := range want {
		if got, ok := owned[p]; !ok || got != o {
			t.Errorf("the owners of %s: %q (present %v), want %q", p, got, ok, o)
		}
	}
	owners := object(t, files.body["owners"])
	if !truthy(owners["present"]) || !truthy(owners["complete"]) || owners["file"] != ".launchway/owners" {
		t.Errorf("the owners: %v", owners)
	}
	patchAndRefusals(t, w)
}

// patchAndRefusals reads the patch of one file of the first pull request and the answers to what is not a pull request, a file or a
// revision.
func patchAndRefusals(t *testing.T, w *diskWorld) {
	t.Helper()
	patch := w.call(t, "acme", "GET", "/repositories/payments/pulls/1/diff?path=src/a.go", "")
	if patch.status != 200 || !strings.Contains(asText(patch.body["text"]), "+func A() {}") {
		t.Errorf("the patch: %+v", patch)
	}
	if a := w.call(t, "acme", "GET", "/repositories/payments/pulls/1/diff?path=README.md", ""); a.status != 422 && a.status != 404 {
		t.Errorf("the patch of a file the pull request did not change: %+v", a)
	}
	if a := w.call(t, "acme", "GET", "/repositories/payments/pulls/1/diff", ""); a.status != 400 && a.status != 422 {
		t.Errorf("a patch with no file named: %+v", a)
	}
	if a := w.call(t, "acme", "GET", "/repositories/payments/pulls/2/files", ""); a.status != 404 {
		t.Errorf("the files of a pull request that is not there: %+v", a)
	}
	// With one revision there is no earlier one to compare.
	if a := w.call(t, "acme", "GET", "/repositories/payments/pulls/1/compare", ""); a.status != 422 {
		t.Errorf("a comparison of the only revision with the one before it: %+v", a)
	}
	// Another Organization's repository of the same name holds no such pull request.
	if a := w.call(t, "other", "GET", "/repositories/payments/pulls/1/files", ""); a.status != 404 {
		t.Errorf("the files read through another Organization: %+v", a)
	}
}

func anyStrings(v any) []string {
	var out []string
	if list, ok := v.([]any); ok {
		for _, e := range list {
			if text, isText := e.(string); isText {
				out = append(out, text)
			}
		}
	}
	return out
}

// asText is a field of an answer as text, "" when it is not text.
func asText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// truthy is a field of an answer that is true.
func truthy(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

// When the changes are more files than a read lists, the owners say they are not complete (GIT-23): the files past the bound have owners
// nobody looked for, so owner approval is never judged met on that answer.
func TestAPullRequestOfMoreFilesThanAReadListsHasIncompleteOwners(t *testing.T) {
	h := newPullHistory(t)
	base := h.commit("first", map[string]string{"README.md": "# payments\n", ".launchway/owners": acmeOwners})
	h.branch("small", base)
	h.commit("two files", map[string]string{"src/a.go": "package a\n", "docs/x.md": "# x\n"})
	h.branch("big", base)
	h.commit("three files", map[string]string{"src/a.go": "package a\n", "docs/x.md": "# x\n", "src/b.go": "package b\n"})
	h.git("checkout", "--quiet", "main")
	w, _ := pullWorldOnDisk(t, h, role.BrowseLimits{MaxFiles: 2}, "main", "small", "big")

	for _, c := range []struct {
		branch   string
		cut      bool
		listed   int
		complete bool
	}{{"small", false, 2, true}, {"big", true, 2, false}} {
		opened := w.call(t, "acme", "POST", "/repositories/payments/pulls", `{"title":"`+c.branch+`","source_branch":"`+c.branch+`","target_branch":"main"}`)
		if opened.status != 201 {
			t.Fatalf("%s: %+v", c.branch, opened)
		}
		number := int(num(opened.body["number"]))
		files := w.call(t, "acme", "GET", "/repositories/payments/pulls/"+strconv.Itoa(number)+"/files", "")
		owners := object(t, files.body["owners"])
		if files.status != 200 || truthy(files.body["files_truncated"]) != c.cut || len(itemsOf2(t, files, "files")) != c.listed || truthy(owners["complete"]) != c.complete {
			t.Errorf("%s: cut %v, listed %d, owners %v; want cut %v, listed %d, complete %v", c.branch, files.body["files_truncated"], len(itemsOf2(t, files, "files")), owners, c.cut, c.listed, c.complete)
		}
		if !c.complete && owners["reason"] == nil {
			t.Errorf("%s: an incomplete answer gives no reason: %v", c.branch, owners)
		}
	}
}

// api calls the module's routes of the Organization acme with the Owner's token, over the real server.
func (w *gitTokenWorld) api(t *testing.T, method, path, body string) (int, map[string]any) {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, w.base+"/v1/organizations/acme/git"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	req.Header.Set("Idempotency-Key", uuid.NewString())
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, rerr := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); rerr != nil || cerr != nil {
		t.Fatal(errors.Join(rerr, cerr))
	}
	out := map[string]any{}
	if len(raw) > 0 {
		if err = json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, raw)
		}
	}
	return res.StatusCode, out
}

// allowForcing writes the rule of refs that lets the branch be forced, as a maintainer would (the operation that makes one asks for a
// recent passkey, which a token has not).
func (w *gitTokenWorld) allowForcing(t *testing.T, repository, pattern string) {
	t.Helper()
	status, repo := w.api(t, "GET", "/repositories/"+repository, "")
	text, isText := repo["id"].(string)
	id, err := uuid.Parse(text)
	if status != 200 || !isText || err != nil {
		t.Fatalf("the repository: %d %v", status, repo)
	}
	org := w.acme.Organization().ID()
	testlib.AsOwner(t, w.dbURL, func(ctx context.Context, tx data.DBTX) error {
		if berr := ledgerfixdb.New(tx).BindOrganization(ctx, org.String()); berr != nil {
			return berr
		}
		_, cerr := gitdb.New(tx).CreateRefRule(ctx, gitdb.CreateRefRuleParams{OrgID: org, ID: uuid.New(), RepositoryID: &id, Pattern: pattern,
			AllowDelete: true, AllowForce: true, AllowDirect: true, AllowCreate: true, CreatorIds: []uuid.UUID{}, BypassIds: []uuid.UUID{}, Now: time.Now(), MadeBy: uuid.New()})
		return cerr
	})
}

// revisionsOf waits until the pull request has the number of revisions given (a push is recorded after it is acknowledged) and returns them.
func (w *gitTokenWorld) revisionsOf(t *testing.T, number, want int) []any {
	t.Helper()
	return w.revisionsWhen(t, number, want, false)
}

// revisionsWhen waits until there are want revisions, and with settled until the facts of them are read, then asks the API for them. The
// wait reads the table and not the API, which limits how often one holder may ask.
func (w *gitTokenWorld) revisionsWhen(t *testing.T, number, want int, settled bool) []any {
	t.Helper()
	status, pull := w.api(t, "GET", "/repositories/payments/pulls/"+strconv.Itoa(number), "")
	id, err := uuid.Parse(asText(pull["id"]))
	if status != 200 || err != nil {
		t.Fatalf("the pull request: %d %v", status, pull)
	}
	eventually(t, "the push to be recorded as a revision", func() bool {
		var rows []gitdb.GitPullRevision
		testlib.AsOwner(t, w.dbURL, func(ctx context.Context, tx data.DBTX) error {
			if berr := ledgerfixdb.New(tx).BindOrganization(ctx, w.acme.Organization().ID().String()); berr != nil {
				return berr
			}
			var qerr error
			rows, qerr = gitdb.New(tx).ListPullRevisions(ctx, gitdb.ListPullRevisionsParams{OrgID: w.acme.Organization().ID(), PullRequestID: id, PageSize: 100})
			return qerr
		})
		if len(rows) < want {
			return false
		}
		for _, r := range rows[:want] {
			if settled && r.IsPending {
				return false
			}
		}
		return true
	})
	status, body := w.api(t, "GET", "/repositories/payments/pulls/"+strconv.Itoa(number)+"/revisions", "")
	list, isList := body["items"].([]any)
	if status != 200 || !isList || len(list) < want {
		t.Fatalf("the revisions: %d %v", status, body)
	}
	return list
}

// A push through the real Git transport, by a real Git client, gives the open pull request it touches a revision at the commit it left:
// a push to the source moves the head, a force push adds a revision marked forced and erases none, and a push to the target moves the
// base. Compare of two revisions shows what a push changed. (The head a force push replaced is no longer reachable from any ref, and a
// read only follows commits that are, so it cannot be compared until the server keeps a ref for each revision.)
func TestARealPushGivesTheOpenPullRequestARevision(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, first := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	w.must(t, dir, "", "checkout", "-q", "-b", "topic")
	second := p.add("a.txt", "a\n")
	p.push("topic")
	status, opened := w.api(t, "POST", "/repositories/payments/pulls", `{"title":"Add a","source_branch":"topic","target_branch":"main"}`)
	if status != 201 || opened["head"] != second || opened["base"] != first {
		t.Fatalf("opened: %d %v", status, opened)
	}
	w.revisionsOf(t, 1, 1)

	third := p.add("b.txt", "b\n")
	p.push("topic")
	p.checkPush(third)
	// A force push: the commit is replaced by another with the same parent. A revision is added and none is erased. A branch is not forced
	// unless a rule of refs covers it and allows it, so the repository has one for the branch.
	w.allowForcing(t, "payments", "refs/heads/topic")
	w.must(t, dir, "", "reset", "-q", "--hard", second)
	rewritten := p.add("c.txt", "c\n")
	p.push("--force", "topic")
	p.checkForcePush(third, rewritten)
	// A push to the target moves the pull request's base.
	w.must(t, dir, "", "checkout", "-q", "main")
	moved := p.add("m.txt", "m\n")
	p.push("main")
	w.revisionsOf(t, 1, 4)
	if status, got := w.api(t, "GET", "/repositories/payments/pulls/1", ""); status != 200 || got["base"] != moved || got["head"] != rewritten || num(got["revisions"]) != 4 {
		t.Errorf("the pull request after a push to its target: %d %v", status, got)
	}
}

// settledRevisions is revisionsOf once the facts of the first want revisions are read: the job that reads whether a push rewrote history
// runs after the push is acknowledged.
func (w *gitTokenWorld) settledRevisions(t *testing.T, number, want int) []any {
	t.Helper()
	return w.revisionsWhen(t, number, want, true)
}

// pushing is a working copy that pushes to a repository of the real server with the Owner's token.
type pushing struct {
	t        *testing.T
	w        *gitTokenWorld
	dir, url string
}

// add commits a file and returns the commit.
func (p *pushing) add(name, body string) string {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, name), []byte(body), 0o600); err != nil {
		p.t.Fatal(err)
	}
	p.w.must(p.t, p.dir, "", "add", name)
	p.w.must(p.t, p.dir, "", "commit", "-q", "-m", "add "+name)
	return p.w.must(p.t, p.dir, "", "rev-parse", "HEAD")
}

// push runs git push with the Owner's token; the arguments after the address are the ones given.
func (p *pushing) push(args ...string) {
	p.t.Helper()
	all := append([]string{"push"}, args[:len(args)-1]...)
	p.w.must(p.t, p.dir, p.w.owner.Text, append(all, p.url, args[len(args)-1])...)
}

// checkPush checks the revision a push to the source gave the first pull request, and that the comparison of the two latest shows it.
func (p *pushing) checkPush(head string) {
	p.t.Helper()
	revs := p.w.settledRevisions(p.t, 1, 2)
	if r := object(p.t, revs[1]); r["head"] != head || truthy(r["forced"]) || num(r["seq"]) != 2 {
		p.t.Errorf("the revision of a push: %v", r)
	}
	status, got := p.w.api(p.t, "GET", "/repositories/payments/pulls/1/compare", "")
	files := itemsOf3(p.t, got, "files")
	if status != 200 || len(files) != 1 || object(p.t, files[0])["path"] != "b.txt" {
		p.t.Errorf("what the push changed: %d %v", status, got)
	}
}

// checkForcePush checks that a force push gave a revision marked forced and that the earlier revision is still there.
func (p *pushing) checkForcePush(replaced, head string) {
	p.t.Helper()
	revs := p.w.settledRevisions(p.t, 1, 3)
	if r := object(p.t, revs[2]); r["head"] != head || !truthy(r["forced"]) {
		p.t.Errorf("the revision of a force push: %v", r)
	}
	if r := object(p.t, revs[1]); r["head"] != replaced {
		p.t.Errorf("the earlier revision after a force push: %v", r)
	}
}

// num is a number of an answer.
func num(v any) float64 {
	if n, ok := v.(float64); ok {
		return n
	}
	return 0
}

func itemsOf3(t *testing.T, m map[string]any, key string) []any {
	t.Helper()
	list, ok := m[key].([]any)
	if !ok {
		t.Fatalf("no %s in %v", key, m)
	}
	return list
}
