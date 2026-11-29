package api

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway/internal/blobstore"
	"github.com/jk-magic-creations/launchway/internal/forge"
	"github.com/jk-magic-creations/launchway/internal/forge/githttp"
	"github.com/jk-magic-creations/launchway/internal/forge/gitssh"
	"github.com/jk-magic-creations/launchway/internal/forge/hosting"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// The wall, stages S3 and S8: Git hosting of one Organization is not reachable from another, over HTTP and over SSH.
// Two Organizations hold the same repository names with different content; a third, with nothing in it, is the control.

type wallGit struct {
	*wallEnv
	h *hosting.Hosting
}

func newWallGit(t *testing.T) *wallGit { return newWallGitWith(t, nil) }

// newWallGitWith is newWallGit with a change to the hosting options (a test that mirrors from a directory allows files).
func newWallGitWith(t *testing.T, tune func(*hosting.Options)) *wallGit {
	t.Helper()
	e := newWallEnv(t)
	blobs, err := blobstore.NewFilesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ho := hosting.Options{Engine: e.eng, Blobs: blobs, Data: t.TempDir(), Server: "wall-git", BaseURL: e.srv.URL, Log: quiet(), Secrets: testSecrets(t, e.eng)}
	ho.Hooks.OnDisabled = e.api.WebhookDisabled
	ho.Hooks.Client = &http.Client{Timeout: 5 * time.Second} // the receivers of the tests are on loopback, which the egress guard refuses
	e.api.Secrets = ho.Secrets
	ho.CloneHost = e.api.Router.CloneHost // each Organization's repositories show clone addresses on its own host
	if tune != nil {
		tune(&ho)
	}
	h, err := hosting.New(t.Context(), ho)
	if err != nil {
		t.Fatal(err)
	}
	e.api.Forge = &ForgeHosting{Provider: h.Provider, Git: githttp.New(githttp.Options{Backend: h.Store, Log: quiet()}), RunTokens: h.RunTokens, Mirrors: h.Mirrors, Keys: h.Keys,
		Rules: h.Rules, Hooks: h.Hooks, Pulls: h.Pulls, Forks: h.Forks, Trash: h, Aliases: h, RepoByID: h.Forge.Repository, Local: h.Store}
	e.api.WirePulls()
	t.Cleanup(h.Pulls.Stop)
	if r, err := e.srv.Client().Get(e.srv.URL + "/healthz"); err == nil {
		_ = r.Body.Close()
	}
	return &wallGit{wallEnv: e, h: h}
}

// remote is the address of a repository over HTTP with the token of base in it; the request is sent to the host of host.
func (g *wallGit) remote(base, path string) string {
	return strings.Replace(g.srv.URL, "http://", "http://git:"+g.token[base]+"@", 1) + "/git/" + path + ".git"
}

// git runs the Git client for the Organization whose address is host (the Host header is what routes it).
func (g *wallGit) git(t *testing.T, host, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "credential.helper=", "-c", "init.defaultBranch=main", "-c", "http.extraHeader=Host: " + host + "." + wallDomain}, args...)...)
	cmd.Dir = dir
	cmd.Env = testlib.GitEnv(t, "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (g *wallGit) mustGit(t *testing.T, host, dir string, args ...string) string {
	t.Helper()
	out, err := g.git(t, host, dir, args...)
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// create makes a repository through the API of base and pushes one commit with a canary to it. It returns the commit.
func (g *wallGit) create(t *testing.T, base, owner, name, canary string) string {
	t.Helper()
	g.mustAs(t, base, "POST", "/api/v1/repositories", fmt.Sprintf(`{"owner":%q,"name":%q}`, owner, name))
	src := t.TempDir()
	g.mustGit(t, base, src, "init", "-q")
	if err := os.WriteFile(filepath.Join(src, "canary.txt"), []byte(canary+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.mustGit(t, base, src, "add", "-A")
	g.mustGit(t, base, src, "commit", "-q", "-m", canary)
	g.mustGit(t, base, src, "push", "-q", g.remote(base, owner+"/"+name), "HEAD:refs/heads/main")
	return strings.TrimSpace(g.mustGit(t, base, src, "rev-parse", "HEAD"))
}

func (g *wallGit) scoped(base string) context.Context {
	return store.WithScope(t0(), g.scope[base])
}

func t0() context.Context { return context.Background() }

func TestTheSameRepositoryNamesInTwoOrganizationsAreTwoRepositories(t *testing.T) {
	g := newWallGit(t)
	shaA := g.create(t, "acme", "ops", "web", "ACME-CANARY")
	shaB := g.create(t, "bravo", "ops", "web", "BRAVO-CANARY")
	g.create(t, "acme", "acme-only", "secret", "ACME-SECRET")
	g.create(t, "bravo", "bravo-only", "vault", "BRAVO-VAULT")
	if shaA == shaB {
		t.Fatal("the two commits are the same")
	}

	// Each clone is its own Organization's content.
	for base, want := range map[string]string{"acme": "ACME-CANARY", "bravo": "BRAVO-CANARY"} {
		dir := t.TempDir()
		g.mustGit(t, base, dir, "clone", "-q", g.remote(base, "ops/web"), "c")
		b, err := os.ReadFile(filepath.Join(dir, "c", "canary.txt"))
		if err != nil || strings.TrimSpace(string(b)) != want {
			t.Errorf("the clone of %s's ops/web holds %q (%v), want %q", base, b, err, want)
		}
	}

	// The lists show each Organization's own repositories; the empty one has none.
	list := func(base string) []string {
		var page struct {
			Items []struct {
				Path string `json:"path"`
				ID   string `json:"id"`
			} `json:"items"`
		}
		if err := json.Unmarshal([]byte(g.mustAs(t, base, "GET", "/api/v1/repositories", "")), &page); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, i := range page.Items {
			out = append(out, i.Path)
		}
		return out
	}
	if got := strings.Join(list("acme"), ","); got != "acme-only/secret,ops/web" {
		t.Errorf("acme lists %s", got)
	}
	if got := strings.Join(list("bravo"), ","); got != "bravo-only/vault,ops/web" {
		t.Errorf("bravo lists %s", got)
	}
	if got := list("empty"); len(got) != 0 {
		t.Errorf("the empty Organization lists %v", got)
	}
	// Repository ids are opaque and differ between the two ops/web.
	idOf := func(base string) string {
		var r struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal([]byte(g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web", "")), &r)
		return r.ID
	}
	if a, b := idOf("acme"), idOf("bravo"); a == "" || a == b || !strings.HasPrefix(a, "rep_") {
		t.Errorf("repository ids: %q %q", a, b)
	}

	// The packs of each Organization are stored under a prefix of its own, and no key is under another's.
	for _, base := range []string{"acme", "bravo"} {
		rows, err := g.eng.Database().Query(t.Context(), `SELECT blob_key FROM repo_packs WHERE repo_id = ?`, idOf(base))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			var key string
			_ = rows.Scan(&key)
			n++
			if !strings.HasPrefix(key, "bases/"+string(g.scope[base].ID())+"/forge/") {
				t.Errorf("%s's pack is stored at %q, not under its own prefix", base, key)
			}
		}
		rows.Close()
		if n == 0 {
			t.Errorf("%s has no pack row", base)
		}
	}

	// B's repository, asked for by A: the answer of a repository that is nowhere.
	for _, p := range []string{"/api/v1/repositories/bravo-only/vault"} {
		code, body := g.as(t, "acme", "GET", p, "")
		ctl, ctlBody := g.as(t, "acme", "GET", "/api/v1/repositories/nothing/there", "")
		if code != 404 || code != ctl || body != ctlBody {
			t.Errorf("%s: %d %s, but a repository that is nowhere is %d %s", p, code, body, ctl, ctlBody)
		}
	}
	// Deleting, changing and moving B's repository from A changes nothing of B's.
	for _, c := range []struct{ method, path, body string }{
		{"DELETE", "/api/v1/repositories/bravo-only/vault", ""},
		{"PATCH", "/api/v1/repositories/bravo-only/vault", `{"visibility":"public"}`},
	} {
		if code, _ := g.as(t, "acme", c.method, c.path, c.body); code != 404 {
			t.Errorf("%s %s from another Organization: %d", c.method, c.path, code)
		}
	}
	if got := strings.Join(list("bravo"), ","); got != "bravo-only/vault,ops/web" {
		t.Errorf("bravo's repositories after acme's attempts: %s", got)
	}
}

var secretsOfAnswer = regexp.MustCompile(`(?i)bravo|acme-only`)

func (g *wallGit) raw(t *testing.T, host, token, method, path string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, g.srv.URL+path, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host + "." + wallDomain
	if token != "" {
		req.SetBasicAuth("git", token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var sb strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		sb.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return resp.StatusCode, sb.String() + "|" + resp.Header.Get("Www-Authenticate")
}

func TestGitOverHTTPAcrossOrganizationsFailsLikeAMissingRepository(t *testing.T) {
	g := newWallGit(t)
	g.create(t, "acme", "ops", "web", "ACME-CANARY")
	g.create(t, "bravo", "ops", "web", "BRAVO-CANARY")
	g.create(t, "bravo", "bravo-only", "vault", "BRAVO-VAULT")
	tokA := g.token["acme"]

	type probe struct{ method, path string }
	probes := func(repo string) []probe {
		return []probe{
			{"GET", "/git/" + repo + "/info/refs?service=git-upload-pack"},
			{"GET", "/git/" + repo + "/info/refs?service=git-receive-pack"},
			{"POST", "/git/" + repo + "/git-upload-pack"},
			{"POST", "/git/" + repo + "/git-receive-pack"},
		}
	}
	// A's own credential, at A's own address, for B's repository, and for one that exists nowhere.
	for i, p := range probes("bravo-only/vault.git") {
		ctlp := probes("nothing/there.git")[i]
		code, body := g.raw(t, "acme", tokA, p.method, p.path)
		ctl, ctlBody := g.raw(t, "acme", tokA, ctlp.method, ctlp.path)
		if code == 200 || code != ctl || body != ctlBody {
			t.Errorf("%s %s: %d %q, but a repository that is nowhere is %d %q", p.method, p.path, code, body, ctl, ctlBody)
		}
		if secretsOfAnswer.MatchString(body) {
			t.Errorf("the answer names the other Organization: %q", body)
		}
	}
	// A's credential at B's address (a token that B does not know), against B's repository, a repository B has not, and a
	// forged token: one answer each.
	for i, p := range probes("bravo-only/vault.git") {
		ctlp := probes("nothing/there.git")[i]
		code, body := g.raw(t, "bravo", tokA, p.method, p.path)
		ctl, ctlBody := g.raw(t, "bravo", tokA, ctlp.method, ctlp.path)
		forged, forgedBody := g.raw(t, "bravo", "lw_"+strings.Repeat("f", 40), p.method, p.path)
		if code == 200 || code != ctl || body != ctlBody || code != forged || body != forgedBody {
			t.Errorf("%s %s with A's token at B's address: %d %q; for a repository that is nowhere %d %q; with a forged token %d %q", p.method, p.path, code, body, ctl, ctlBody, forged, forgedBody)
		}
	}
	// A's address, B's credential: also nothing.
	if code, _ := g.raw(t, "acme", g.token["bravo"], "GET", "/git/ops/web.git/info/refs?service=git-upload-pack"); code == 200 {
		t.Error("B's token was accepted at A's address")
	}
	// An address that names no Organization.
	if code, _ := g.raw(t, "nosuch", tokA, "GET", "/git/ops/web.git/info/refs?service=git-upload-pack"); code != 404 {
		t.Errorf("an address that names no Organization: %d", code)
	}

	// The Git client: a clone and a push of B's repository from A fail like a missing repository, and push nothing.
	norm := func(s, repo string) string { return strings.NewReplacer(repo, "REPO", g.srv.URL, "URL").Replace(s) }
	dir := t.TempDir()
	cloneOut, err := g.git(t, "acme", dir, "clone", "-q", g.remote("acme", "bravo-only/vault"), "x")
	cloneCtl, errCtl := g.git(t, "acme", dir, "clone", "-q", g.remote("acme", "nothing/there"), "y")
	if err == nil || errCtl == nil || norm(cloneOut, "bravo-only/vault") != norm(cloneCtl, "nothing/there") {
		t.Errorf("clone across Organizations: %v %q; a repository that is nowhere: %v %q", err, cloneOut, errCtl, cloneCtl)
	}
	src := t.TempDir()
	g.mustGit(t, "acme", src, "init", "-q")
	_ = os.WriteFile(filepath.Join(src, "evil.txt"), []byte("EVIL\n"), 0o644)
	g.mustGit(t, "acme", src, "add", "-A")
	g.mustGit(t, "acme", src, "commit", "-q", "-m", "evil")
	pushOut, err := g.git(t, "acme", src, "push", g.remote("acme", "bravo-only/vault"), "HEAD:refs/heads/evil")
	pushCtl, errCtl := g.git(t, "acme", src, "push", g.remote("acme", "nothing/there"), "HEAD:refs/heads/evil")
	if err == nil || errCtl == nil || norm(pushOut, "bravo-only/vault") != norm(pushCtl, "nothing/there") {
		t.Errorf("push across Organizations: %v %q; a repository that is nowhere: %v %q", err, pushOut, errCtl, pushCtl)
	}
	// B's repository is as it was.
	refs := g.mustGit(t, "bravo", t.TempDir(), "ls-remote", g.remote("bravo", "bravo-only/vault"))
	if strings.Contains(refs, "evil") || !strings.Contains(refs, "refs/heads/main") {
		t.Errorf("B's refs after A's push: %q", refs)
	}
	// The same repository name in A is A's, not B's: a push there lands in A only.
	g.mustGit(t, "acme", src, "push", "-q", g.remote("acme", "ops/web"), "HEAD:refs/heads/evil")
	if got := g.mustGit(t, "bravo", t.TempDir(), "ls-remote", g.remote("bravo", "ops/web")); strings.Contains(got, "evil") {
		t.Errorf("a push to A's ops/web showed in B's: %q", got)
	}
}

// ---- SSH ----

func sshKeyPair(t *testing.T) (ssh.Signer, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	sp, _ := ssh.NewPublicKey(pub)
	return signer, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp)))
}

// advertise connects as user and asks the server to serve a repository's refs, returning what it says and what it
// is told; an error is a refusal to connect.
func advertise(t *testing.T, addr, user string, signer ssh.Signer, repo string) (stdout, stderr string, exit int, err error) {
	t.Helper()
	c, err := ssh.Dial("tcp", addr, &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 10 * time.Second})
	if err != nil {
		return "", "", -1, err
	}
	defer c.Close()
	sess, err := c.NewSession()
	if err != nil {
		return "", "", -1, err
	}
	defer sess.Close()
	var out, errb strings.Builder
	sess.Stdout, sess.Stderr, sess.Stdin = &out, &errb, strings.NewReader("0000")
	runErr := sess.Run("git-upload-pack '" + repo + ".git'")
	exit = 0
	if x, ok := runErr.(*ssh.ExitError); ok {
		exit = x.ExitStatus()
	} else if runErr != nil {
		exit = -1
	}
	return out.String(), errb.String(), exit, nil
}

func TestGitOverSSHResolvesTheOrganizationFromTheUserName(t *testing.T) {
	g := newWallGit(t)
	shaA := g.create(t, "acme", "ops", "web", "ACME-CANARY")
	shaB := g.create(t, "bravo", "ops", "web", "BRAVO-CANARY")
	g.create(t, "bravo", "bravo-only", "vault", "BRAVO-VAULT")

	addr := make(chan net.Addr, 1)
	if err := g.api.StartSSH(t.Context(), SSHOptions{Listen: "127.0.0.1:0", Ready: func(a net.Addr) { addr <- a }}); err != nil {
		t.Fatal(err)
	}
	host := (<-addr).String()
	signer, pub := sshKeyPair(t)
	// The same public key is registered in A and in B (two rows, one in each) and not in the empty Organization.
	for _, base := range []string{"acme", "bravo"} {
		body, _ := json.Marshal(map[string]string{"name": "laptop", "public_key": pub})
		if code, out := g.as(t, base, "POST", "/api/v1/user/ssh-keys", string(body)); code != 201 {
			t.Fatalf("adding the key in %s: %d %s", base, code, out)
		}
	}

	// Each user name reaches its own Organization's repository, and sees its own commit.
	for user, want := range map[string]string{"git+acme": shaA, "git+bravo": shaB} {
		out, errOut, exit, err := advertise(t, host, user, signer, "ops/web")
		if err != nil || exit != 0 || !strings.Contains(out, want) {
			t.Errorf("%s: %v exit %d %q %q; want %s", user, err, exit, out, errOut, want)
		}
	}
	// B's own repository from A's name: the answer of a repository that is nowhere.
	_, errVault, exitVault, err := advertise(t, host, "git+acme", signer, "bravo-only/vault")
	_, errNone, exitNone, err2 := advertise(t, host, "git+acme", signer, "nothing/there")
	if err != nil || err2 != nil || exitVault == 0 || exitVault != exitNone || strings.ReplaceAll(errVault, "bravo-only/vault", "R") != strings.ReplaceAll(errNone, "nothing/there", "R") {
		t.Errorf("B's repository over A's name: %v exit %d %q; nowhere: %v exit %d %q", err, exitVault, errVault, err2, exitNone, errNone)
	}
	// An Organization with no key of this person, one that is not there, the default one (which has none), a user name of the
	// wrong shape: one refusal, the same for all.
	var refusals []string
	for _, user := range []string{"git+empty", "git+nosuch", "git+default", "git", "git+", "git+-", "git+ACME ", "git+admin"} {
		_, _, _, err := advertise(t, host, user, signer, "ops/web")
		if err == nil {
			t.Errorf("%q was served", user)
			continue
		}
		refusals = append(refusals, err.Error())
	}
	for _, r := range refusals[1:] {
		if r != refusals[0] {
			t.Errorf("the refusals differ: %q and %q", refusals[0], r)
		}
	}
	// The key's last use was recorded in the Organization it was used in only.
	if ks, err := g.h.Keys.List(g.scoped("acme"), "user", "ada"); err != nil || len(ks) != 1 || ks[0].LastUsedAt.IsZero() {
		t.Errorf("A's key: %+v %v", ks, err)
	}
	if ks, err := g.h.Keys.List(g.scoped("empty"), "user", "ada"); err != nil || len(ks) != 0 {
		t.Errorf("the empty Organization's keys: %+v %v", ks, err)
	}
	var _ = forge.Private
}

// An Organization's ceiling on repositories counts its own and stops it alone.
func TestAnOrganizationsRepositoryCeilingStopsThatOrganizationOnly(t *testing.T) {
	g := newWallGit(t)
	if err := store.NewLimits(g.eng.StoreEnv()).Set(g.scope["empty"], store.BaseLimits{Weight: 1, MaxRepos: 1}, "operator", 1); err != nil {
		t.Fatal(err)
	}
	g.mustAs(t, "empty", "POST", "/api/v1/repositories", `{"owner":"ops","name":"one"}`)
	if code, body := g.as(t, "empty", "POST", "/api/v1/repositories", `{"owner":"ops","name":"two"}`); code != 409 || !strings.Contains(body, "(1)") {
		t.Errorf("a second repository over a ceiling of one: %d %s", code, body)
	}
	for _, n := range []string{"one", "two", "three"} {
		g.mustAs(t, "acme", "POST", "/api/v1/repositories", `{"owner":"ops","name":"`+n+`"}`)
	}
}

// A person who signs in over SSH with a certificate is the default Organization's, with its scope set, so that nothing
// they ask for is answered as not found; for another Organization's user name certificates are refused.
func TestCertificatePrincipalsAreTheDefaultOrganizationsWithAScope(t *testing.T) {
	g := newWallGit(t)
	h := sshHandler{g.api}
	cert := &ssh.Certificate{Serial: 7}
	id, err := h.AuthenticatePrincipals(gitssh.WithUser(t.Context(), "git"), []string{"ada"}, cert, "")
	if err != nil {
		t.Fatal(err)
	}
	d, ok := id.Data.(sshCaller)
	if !ok || d.base != g.eng.LiveScope() || d.id == nil || d.id.base != g.eng.LiveScope() {
		t.Fatalf("the caller of a certificate has no scope: %+v", d)
	}
	if _, err := h.AuthenticatePrincipals(gitssh.WithUser(t.Context(), "git+acme"), []string{"ada"}, cert, ""); err == nil {
		t.Error("a certificate was accepted for another Organization")
	}
}
