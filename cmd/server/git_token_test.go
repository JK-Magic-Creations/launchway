package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// ownerSession is the browser session of an Owner who accepted an invitation, and the passkey it can prove itself again with.
type ownerSession struct {
	cookies map[string]string
	auth    *webauthntest.Authenticator
	passkey *webauthntest.Passkey
}

// stepUp proves the passkey again, so that the session holds a fresh one, which a decision needs.
func (o *ownerSession) stepUp(t *testing.T, r *running) {
	t.Helper()
	status, body := r.browse(o.cookies, "POST", "/v1/access/member/step-up/start", map[string]any{})
	var st access.StartedRequest
	if err := json.Unmarshal(body, &st); status != 200 || err != nil {
		t.Fatalf("start the step-up: %d %s", status, body)
	}
	as, err := o.auth.Assert(st.Options.Challenge, o.passkey)
	if err != nil {
		t.Fatal(err)
	}
	if status, body = r.browse(o.cookies, "POST", "/v1/access/member/step-up/finish", map[string]any{"ceremony": st.Ceremony, "credential": as}); status != 204 {
		t.Fatalf("finish the step-up: %d %s", status, body)
	}
}

// aNamedOrganizationWithItsOwner makes the Organization named by slug and has its Owner accept the invitation, as a browser would; the
// Owner's session is what it answers.
func aNamedOrganizationWithItsOwner(t *testing.T, r *running, operator map[string]string, slug string) *ownerSession {
	t.Helper()
	status, body := r.browse(operator, "POST", "/v1/operator/organizations", map[string]string{"slug": slug, "name": slug, "key": "create-" + slug + "-1"})
	var created struct {
		Invitation struct {
			Link string `json:"link"`
		} `json:"invitation"`
	}
	if err := json.Unmarshal(body, &created); status != 201 || err != nil {
		t.Fatalf("create: %d %s", status, body)
	}
	return whoAccepts(t, r, created.Invitation.Link)
}

// whoAccepts is the browser of a new person who accepts the invitation of the link with a new passkey.
func whoAccepts(t *testing.T, r *running, link string) *ownerSession {
	t.Helper()
	_, text, _ := strings.Cut(link, "#")
	joined := map[string]string{}
	status, body := r.browse(joined, "POST", "/v1/access/invitations/start", map[string]string{"invitation": text})
	var o access.CreationOptions
	if err := json.Unmarshal(body, &o); status != 200 || err != nil {
		t.Fatalf("start: %d %s", status, body)
	}
	handle, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	auth := webauthntest.New(publicOrigin, "launchway.test")
	passkey, reg, err := auth.Register(o.Challenge, handle)
	if err != nil {
		t.Fatal(err)
	}
	if status, body = r.browse(joined, "POST", "/v1/access/invitations/finish", map[string]any{"credential": reg}); status != 204 {
		t.Fatalf("finish: %d %s", status, body)
	}
	return &ownerSession{cookies: joined, auth: auth, passkey: passkey}
}

// gitTokenWorld is a running server with the Git listener, two Organizations and a token of each role in the first.
type gitTokenWorld struct {
	addr, root, binary string
	dbURL              string // the database the server uses
	svc                *access.Service
	client             *httpclient.Client
	base               string // the address of the API
	p                  parts
	acme, beta         tenancy.Scope
	owner, viewer      access.Minted
	stranger           access.Minted // an Owner's token of the other Organization
	r                  *running
	session            *ownerSession // the Owner of acme in a browser, for what a token may not do
	logs               *lockedBuffer // the server's log
	rights             *watchedRights
	recheck            *watchedSessions
}

// watchedSessions is the server's own Authenticator, which runs before, when it is set, each time a caller's credential is asked for again.
type watchedSessions struct {
	*access.Service
	before atomic.Pointer[func()]
}

func (s *watchedSessions) RecheckCredential(ctx context.Context, p api.Principal) error {
	if before := s.before.Load(); before != nil {
		(*before)()
	}
	return s.Service.RecheckCredential(ctx, p)
}

// watchedRights is the server's own Authorizer, which tells a test of each question about an operation it watches.
type watchedRights struct {
	*access.Service
	watch []string
	asked chan struct{}
	// refused holds, by refusalOf, each operation a token was refused by the Authorizer.
	refused sync.Map
}

// refusalOf names a token's question about an operation.
func refusalOf(operation string, token uuid.UUID) string { return operation + " " + token.String() }

func (r *watchedRights) note(req api.AuthzRequest, err error) {
	if err != nil {
		r.refused.Store(refusalOf(req.OperationID, req.Principal.TokenRef), true)
	}
}

func (r *watchedRights) Authorize(ctx context.Context, req api.AuthzRequest) error {
	err := r.Service.Authorize(ctx, req)
	r.note(req, err)
	if slices.Contains(r.watch, req.OperationID) {
		r.asked <- struct{}{}
	}
	return err
}

func (r *watchedRights) AuthorizeIn(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	err := r.Service.AuthorizeIn(ctx, u, req)
	r.note(req, err)
	if slices.Contains(r.watch, req.OperationID) {
		r.asked <- struct{}{}
	}
	return err
}

// mint makes a token of the role for the Owner of the Organization, as the Owner would.
func (w *gitTokenWorld) mint(t *testing.T, scope tenancy.Scope, grant string) access.Minted {
	t.Helper()
	member, err := w.svc.SoleOwner(t.Context(), scope.Organization().ID())
	if err != nil {
		t.Fatal(err)
	}
	var m access.Minted
	err = wall.InOrg(actortest.User(t.Context(), uuid.New(), uuid.New()), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		var merr error
		m, merr = w.svc.MintToken(ctx, tx, scope, access.NewToken{Holder: access.TokenHolder{Kind: access.HolderMember, ID: member}, Name: "git",
			Role: grant, Life: access.PersonalLife, CreatedByKind: access.MadeByMember, CreatedBy: member})
		return merr
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func newGitTokenWorld(t *testing.T) *gitTokenWorld { return newGitTokenWorldWith(t, publicGitURL) }

// newGitTokenWorldWith is newGitTokenWorld with the public address of the server's Git given, a path prefix included; a prefix is also
// the extra address prefix the transport answers at, as an installation that has one sets it.
func newGitTokenWorldWith(t *testing.T, public string, extra ...string) *gitTokenWorld {
	t.Helper()
	return newGitTokenWorldOn(t, newSetup(t), public, extra...)
}

// gitTokenWorldSweeping is newGitTokenWorldWith on a server that carries on deletions every so often (zero: as the server does).
func gitTokenWorldSweeping(t *testing.T, public string, every time.Duration, extra ...string) *gitTokenWorld {
	t.Helper()
	return gitTokenWorldWired(t, public, wiring{sweepEvery: every}, extra...)
}

// gitTokenWorldWired is newGitTokenWorldWith on a server with the wiring given besides the world's own.
func gitTokenWorldWired(t *testing.T, public string, wired wiring, extra ...string) *gitTokenWorld {
	t.Helper()
	return gitTokenWorldOf(t, newSetup(t), public, wired, extra...)
}

// newGitTokenWorldOn is newGitTokenWorldWith on a setup made by the test, such as one whose database is in the middle of a rollout.
func newGitTokenWorldOn(t *testing.T, s setup, public string, extra ...string) *gitTokenWorld {
	t.Helper()
	return gitTokenWorldOf(t, s, public, wiring{}, extra...)
}

// gitTokenWorldOf is the world on the setup and with the wiring given.
func gitTokenWorldOf(t *testing.T, s setup, public string, wired wiring, extra ...string) *gitTokenWorld {
	t.Helper()
	w := &gitTokenWorld{root: privateRoot(t), binary: testlib.NeedTool(t, "git")}
	w.dbURL = s.url
	w.addr = freeAddress(t)
	s.args = append(s.args, "-git-listen", w.addr, "-git-root", w.root, "-git-binary", w.binary, "-git-public-url", public)
	s.args = append(s.args, extra...)
	var mu sync.Mutex
	logs := &lockedBuffer{}
	w.logs = logs
	ctx, stop := context.WithCancel(t.Context())
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the server's log:\n%s", logs.String())
		}
	})
	wired.gitRunner, wired.clock = gitRunner{clk: gitDoorClock{}}, gitDoorClock{}
	wired.composed = func(p *parts) {
		mu.Lock()
		defer mu.Unlock()
		w.p = *p
	}
	wired.hooksOf = func(svc *access.Service) (api.Authenticator, api.UnitAuthorizer) {
		mu.Lock()
		defer mu.Unlock()
		w.svc = svc
		w.rights = &watchedRights{Service: svc, watch: []string{"gitCommitFiles", "pipelinesCancelFlight", "pipelinesRerunFlight"}, asked: make(chan struct{}, 64)}
		w.recheck = &watchedSessions{Service: svc}
		return w.recheck, w.rights
	}
	r := launchLogging(ctx, t, s, wired, stop, logs)
	w.client, w.base = r.client, r.base
	operator := map[string]string{}
	r.registerWith(operator, hostCodeOf(t, s))
	w.r, w.session = r, aNamedOrganizationWithItsOwner(t, r, operator, "acme")
	aNamedOrganizationWithItsOwner(t, r, operator, "beta")
	mu.Lock()
	defer mu.Unlock()
	scope := func(slug string) tenancy.Scope {
		org, err := w.p.cell.GetBySlug(t.Context(), slug)
		if err != nil {
			t.Fatal(err)
		}
		return admin.OrgScope(org)
	}
	w.acme, w.beta = scope("acme"), scope("beta")
	// The tests of this world read public repositories, which acme allows.
	testlib.Seed(t, s.url, w.acme.Organization().ID(), script(t, "allow_public.sql"))
	w.owner, w.viewer, w.stranger = w.mint(t, w.acme, access.RoleOwner), w.mint(t, w.acme, access.RoleViewer), w.mint(t, w.beta, access.RoleOwner)
	t.Cleanup(func() {
		r.stop()
		<-r.done
	})
	return w
}

// repository makes a repository of the Organization acme, in the module's tables and on the Git server's disk.
func (w *gitTokenWorld) repository(t *testing.T, name string, visibility gitmodule.Visibility) {
	t.Helper()
	body := fmt.Sprintf(`{"name":%q}`, name)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, w.base+"/v1/organizations/acme/git/repositories", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "repository-"+name)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, rerr := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); rerr != nil || cerr != nil {
		t.Fatal(errors.Join(rerr, cerr))
	}
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("a repository made with the Owner's token: %d %s", res.StatusCode, raw)
	}
	if visibility != gitmodule.Private {
		w.setVisibility(t, name, res.Header.Get("ETag"), visibility)
	}
	// The server's own job makes the repository on its disk: the transport answers the repository once it is there.
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	ready := false
	if err = wait.Every(ctx, 50*time.Millisecond, func(ctx context.Context) {
		if status, _ := w.askIn(ctx, t, "acme", name, "Bearer "+w.owner.Text); status == http.StatusOK {
			ready = true
			cancel()
		}
	}); err != nil && !ready && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if !ready {
		t.Fatalf("the repository %s was not on the server's disk in 30 seconds", name)
	}
}

// setVisibility sets the visibility of a repository of acme with the Owner's token: a repository is made private, and its visibility is
// set afterward by its own operation.
func (w *gitTokenWorld) setVisibility(t *testing.T, name, etag string, visibility gitmodule.Visibility) {
	t.Helper()
	body := fmt.Sprintf(`{"visibility":%q}`, string(visibility))
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPut, w.base+"/v1/organizations/acme/git/repositories/"+name+"/visibility", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", etag)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	raw, rerr := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); rerr != nil || cerr != nil {
		t.Fatal(errors.Join(rerr, cerr))
	}
	if res.StatusCode != http.StatusOK {
		t.Fatalf("the visibility of %s set with the Owner's token: %d %s", name, res.StatusCode, raw)
	}
}

// git runs the Git client in dir with the token as a Bearer credential (what the transport takes over plain HTTP: it refuses Basic
// there), never asking anyone for one, and returns what it printed with the token hidden.
func (w *gitTokenWorld) git(t *testing.T, dir, token string, args ...string) (string, error) {
	t.Helper()
	return w.gitIn(t.Context(), dir, token, args...)
}

// gitIn is git under a context of its own, for a test that asks until something is so.
func (w *gitTokenWorld) gitIn(ctx context.Context, dir, token string, args ...string) (string, error) {
	all := []string{"-c", "protocol.version=2", "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "-c", "init.defaultBranch=main"}
	if token != "" {
		all = append(all, "-c", "http.extraHeader=Authorization: Bearer "+token)
	}
	env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "SSH_ASKPASS_REQUIRE=never"}
	res, err := proc.Run(ctx, proc.Command{Program: w.binary, Args: append(all, args...), Env: env, Dir: dir, Timeout: time.Minute})
	out := string(res.Stdout) + string(res.Stderr)
	if token != "" {
		out = strings.ReplaceAll(out, token, "<token>")
	}
	return out, err
}

// must is git that fails the test when Git fails.
func (w *gitTokenWorld) must(t *testing.T, dir, token string, args ...string) string {
	t.Helper()
	out, err := w.git(t, dir, token, args...)
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args[:1], err, out)
	}
	return strings.TrimSpace(out)
}

// local makes a working copy with one commit and returns its directory and the commit.
func (w *gitTokenWorld) local(t *testing.T) (dir, head string) {
	t.Helper()
	dir = t.TempDir()
	w.must(t, dir, "", "init", "-q", ".")
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("first\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.must(t, dir, "", "add", "README")
	w.must(t, dir, "", "commit", "-q", "-m", "first")
	return dir, w.must(t, dir, "", "rev-parse", "HEAD")
}

func (w *gitTokenWorld) url(org, name string) string {
	return "http://" + w.addr + "/" + org + "/" + name + ".git"
}

// ask reads the advertisement of a fetch with the header given and returns the status and the body.
func (w *gitTokenWorld) ask(t *testing.T, org, name, header string) (int, string) {
	t.Helper()
	return w.askIn(t.Context(), t, org, name, header)
}

// askIn is ask in the context given.
func (w *gitTokenWorld) askIn(ctx context.Context, t *testing.T, org, name, header string) (int, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.url(org, name)+"/info/refs?service=git-upload-pack", nil)
	if err != nil {
		t.Fatal(err)
	}
	if header != "" {
		req.Header.Set("Authorization", header)
	}
	res, err := w.client.Do(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	body, rerr := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); rerr != nil || cerr != nil {
		t.Fatal(errors.Join(rerr, cerr))
	}
	return res.StatusCode, string(body)
}

// Over the real server, with the real Git client, a token carries what its grant and its holder hold: an Owner's token pushes to a
// repository and what it pushed is read back; a viewer's token reads a private repository and is refused its push, and the push
// leaves the repository as it was; with no credential neither works.
func TestAnApiTokenPushesAndFetchesOverTheGitTransportAsItsGrantAllows(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "secret", gitmodule.Private)
	local, head := w.local(t)
	secret := w.url("acme", "secret")
	for name, token := range map[string]string{"no credential": "", "a viewer's token": w.viewer.Text, "the token of another Organization": w.stranger.Text} {
		if out, err := w.git(t, local, token, "push", secret, "main"); err == nil {
			t.Fatalf("a push with %s was taken: %s", name, out)
		}
	}
	if out := w.must(t, t.TempDir(), w.viewer.Text, "ls-remote", secret); strings.Contains(out, head) {
		t.Fatalf("the repository after the refused pushes holds the commit: %s", out)
	}
	w.must(t, local, w.owner.Text, "push", secret, "main")
	copies := t.TempDir()
	w.must(t, copies, w.viewer.Text, "clone", "-q", secret, "copy")
	clone := filepath.Join(copies, "copy")
	if got := w.must(t, clone, "", "rev-parse", "HEAD"); got != head {
		t.Errorf("the clone holds %q, want the pushed commit %s", got, head)
	}
	if got := w.must(t, clone, "", "show", "HEAD:README"); got != "first" {
		t.Errorf("the clone's file: %q", got)
	}
	if out, err := w.git(t, t.TempDir(), "", "clone", "-q", secret, "anon"); err == nil {
		t.Errorf("a clone of the private repository with no credential: %s", out)
	}
}

// A private repository and a missing one are answered alike: sign in to a caller with no credential or a refused one, not found to
// a caller that is someone (of any Organization); a good token of the Organization reads the private one.
func TestAPrivateRepositoryAndAMissingOneAreAnsweredAlikeOverTheGitTransport(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "secret", gitmodule.Private)
	for name, c := range map[string]struct {
		header string
		want   int
	}{
		"no credential":                {"", http.StatusUnauthorized},
		"a wrong token":                {"Bearer " + otherLast(w.viewer.Text), http.StatusUnauthorized},
		"another Organization's token": {"Bearer " + w.stranger.Text, http.StatusNotFound},
	} {
		privateStatus, privateBody := w.ask(t, "acme", "secret", c.header)
		missingStatus, missingBody := w.ask(t, "acme", "missing", c.header)
		if privateStatus != c.want || missingStatus != c.want || strings.ReplaceAll(privateBody, "secret", "x") != strings.ReplaceAll(missingBody, "missing", "x") {
			t.Errorf("%s: a private repository is answered %d %q, a missing one %d %q, want %d", name, privateStatus, privateBody, missingStatus, missingBody, c.want)
		}
	}
	if status, _ := w.ask(t, "acme", "secret", "Bearer "+w.viewer.Text); status != http.StatusOK {
		t.Errorf("a viewer's token reads the private repository: %d", status)
	}
	if status, _ := w.ask(t, "acme", "missing", "Bearer "+w.viewer.Text); status != http.StatusNotFound {
		t.Errorf("a viewer's token and a missing repository: %d", status)
	}
}

// On the real server, with the limits the server is built with, a token that asks more often than its limit allows is answered 429 with
// Retry-After, and an anonymous request is not slowed by it (a token of another holder is shown by TestATokenOverItsLimitOnTheGitDoorIsToldToSlowDown). The server's clock is the real one, so the limit refills slowly while the requests are made.
func TestATokenOverTheServersOwnLimitIsToldToSlowDownByTheRealGitDoor(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "open", gitmodule.Public)
	burst := api.DefaultBuckets().Token.Burst
	header := "Bearer " + w.viewer.Text
	// The server's clock is the real one, so the limit refills at its rate while the requests are made: ask a little past the burst.
	var limited *http.Response
	for i := 0; i < burst+60 && limited == nil; i++ {
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.url("acme", "open")+"/info/refs?service=git-upload-pack", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", header)
		res, err := w.client.Do(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		if cerr := res.Body.Close(); cerr != nil {
			t.Fatal(cerr)
		}
		switch {
		case res.StatusCode == http.StatusTooManyRequests:
			limited = res
		case res.StatusCode != http.StatusOK:
			t.Fatalf("request %d: %d", i+1, res.StatusCode)
		}
	}
	if limited == nil {
		t.Fatal("no request past the burst was told to slow down")
	}
	if seconds, aerr := strconv.Atoi(limited.Header.Get("Retry-After")); aerr != nil || seconds < 1 {
		t.Errorf("Retry-After %q", limited.Header.Get("Retry-After"))
	}
	if status, body := w.ask(t, "acme", "open", ""); status != http.StatusOK {
		t.Errorf("an anonymous request after the token was limited: %d %s", status, body)
	}
}

// A token that has used its limit is answered 429 with Retry-After, and a request that is not of that token (anonymous, or of another
// token) is not held by it.
func TestATokenOverItsLimitOnTheGitDoorIsToldToSlowDown(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	token := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	other := api.Principal{ID: uuid.New(), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}
	authn := tokenAuthn{"test-only-not-a-secret": token, "test-only-another-holder": other}
	tune := func(cfg *api.TransportConfig) {
		cfg.Limiter = api.NewTokenBucket(w.clk, api.BucketConfig{Token: api.Bucket{PerSecond: 1, Burst: 2}, MaxKeys: 100})
	}
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	h := w.server(t, authn, anyReadPermission{}, tune)
	header := map[string]string{"Authorization": "test-only-not-a-secret"}
	var statuses []int
	for range 3 {
		res := transportResponse(t, h, http.MethodGet, host+"/acme/open.git/info/refs?service=git-upload-pack", "", header)
		statuses = append(statuses, res.Code)
		if res.Code == http.StatusTooManyRequests && res.Header().Get("Retry-After") == "" {
			t.Error("a 429 with no Retry-After")
		}
	}
	if statuses[0] != http.StatusOK || statuses[1] != http.StatusOK || statuses[2] != http.StatusTooManyRequests {
		t.Errorf("the statuses of three requests of a token of two: %v", statuses)
	}
	if status, _ := transportRequest(t, h, http.MethodGet, host+"/acme/open.git/info/refs?service=git-upload-pack", "", nil); status == http.StatusTooManyRequests {
		t.Error("an anonymous request was held by a token's limit")
	}
	if status, _ := transportRequest(t, h, http.MethodGet, host+"/acme/open.git/info/refs?service=git-upload-pack", "", map[string]string{"Authorization": "test-only-another-holder"}); status != http.StatusOK {
		t.Errorf("the token of another holder was held by the limit of the first: %d", status)
	}
}

// tokenAuthn knows headers by the principal each is.
type tokenAuthn map[string]api.Principal

func (a tokenAuthn) AuthenticateTransport(_ context.Context, header string) (api.Principal, error) {
	return a[header], nil
}

// anyReadPermission allows git.read and nothing else.
type anyReadPermission struct{}

func (anyReadPermission) Authorize(_ context.Context, req api.AuthzRequest) error {
	if req.Permission == "git.read" {
		return nil
	}
	return api.ErrDenied
}

// auditEntries is the entries of the Organization acme's audit trail of the kind, read with the Owner's token on the real server.
func (w *gitTokenWorld) auditEntries(t *testing.T, kind string, want int) []trail.Entry {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.base+"/v1/organizations/acme/audit-trail?kind="+kind, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	body, rerr := io.ReadAll(res.Body)
	if cerr := res.Body.Close(); rerr != nil || cerr != nil {
		t.Fatal(errors.Join(rerr, cerr))
	}
	var page trail.EntryPage
	if err = json.Unmarshal(body, &page); res.StatusCode != http.StatusOK || err != nil || len(page.Items) < want {
		t.Fatalf("the audit trail of the kind %s, want %d entries: %d %s", kind, want, res.StatusCode, body)
	}
	return page.Items
}

// A push over the Git door is in the Organization's ledger as the act of the token that made it, naming the ref it moved; the use of a
// token at a transport is noted from the caller's address (TestTheUseOfATokenAtTheTransportIsNotedFromTheCallersAddress).
func TestTheGitDoorRecordsThePushAsTheTokensOwn(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "secret", gitmodule.Private)
	local, _ := w.local(t)
	w.must(t, local, w.owner.Text, "push", w.url("acme", "secret"), "main")
	pushed := w.auditEntries(t, "git.push_ref_updated", 1)
	if len(pushed) != 1 || pushed[0].Actor.Via != "token" || pushed[0].Actor.Token == nil || *pushed[0].Actor.Token != w.owner.ID {
		t.Errorf("the push is in the ledger as %+v", pushed)
	}
}

// A mirror push with a token into an empty repository takes every namespace the repositories the platform replaces hold, branches,
// tags, review refs and imported refs, and each is there afterwards with the object it was pushed with: none is dropped without a
// word.
func TestAMirrorPushWithATokenIntoAnEmptyRepositoryKeepsEveryRefNamespace(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "mirror", gitmodule.Private)
	local, head := w.local(t)
	w.must(t, local, "", "branch", "-M", "main")
	w.must(t, local, "", "branch", "feature/one")
	w.must(t, local, "", "tag", "v1")
	w.must(t, local, "", "tag", "-a", "-m", "annotated", "v2")
	for _, ref := range []string{"refs/pull/7/head", "refs/pull/7/merge", "refs/imported/gitea/42", "refs/changes/01/1/1", "refs/notes/review"} {
		w.must(t, local, "", "update-ref", ref, head)
	}
	w.must(t, local, w.owner.Text, "push", "--mirror", w.url("acme", "mirror"))
	listed := w.must(t, local, w.owner.Text, "ls-remote", w.url("acme", "mirror"))
	for _, ref := range []string{"refs/heads/main", "refs/heads/feature/one", "refs/tags/v1", "refs/tags/v2", "refs/pull/7/head", "refs/pull/7/merge",
		"refs/imported/gitea/42", "refs/changes/01/1/1", "refs/notes/review"} {
		if !strings.Contains(listed, "\t"+ref+"\n") && !strings.HasSuffix(listed, "\t"+ref) {
			t.Errorf("after the mirror push %s is not in the repository:\n%s", ref, listed)
		}
	}
}

// otherLast is the text with its last character changed to one it does not end in.
func otherLast(text string) string {
	last := "0"
	if strings.HasSuffix(text, last) {
		last = "1"
	}
	return text[:len(text)-1] + last
}
