package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// gitDoorRunner uses the real program only while a test makes its fixture. Once serving begins every pack process is fake.
type gitDoorClock struct{}

func (gitDoorClock) Now() time.Time                  { return time.Now() }
func (gitDoorClock) Since(t time.Time) time.Duration { return time.Since(t) }
func (gitDoorClock) Until(t time.Time) time.Duration { return time.Until(t) }

type gitDoorRunner struct {
	mu     sync.Mutex
	setup  bool
	stream func(context.Context, role.Process) error
	runs   atomic.Int64
}

func (r *gitDoorRunner) Run(ctx context.Context, p role.Process) error {
	r.mu.Lock()
	setup, stream := r.setup, r.stream
	r.mu.Unlock()
	if len(p.Args) > 0 && p.Args[len(p.Args)-1] == "version" {
		_, err := io.WriteString(p.Stdout, "git version 2.56.1\n")
		return err
	}
	if setup {
		if _, ok := ctx.Deadline(); !ok {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
		}
		return (gitRunner{clk: gitDoorClock{}}).Run(ctx, p)
	}
	r.runs.Add(1)
	if stream == nil {
		return errors.New("the fake transport runner was not given a stream")
	}
	return stream(ctx, p)
}

func (r *gitDoorRunner) set(setup bool, stream func(context.Context, role.Process) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.setup, r.stream = setup, stream
}

type gitDoorWorld struct {
	started moduletest.Started
	cell    *admin.Cell
	scope   tenancy.Scope
	rec     *recordtest.MemoryRecorder
	units   *work.Checker
	parts   gitDoorParts
	storage *role.Storage
	runner  *gitDoorRunner
	root    string
	binary  string
	url     string
	hosting *gitmodule.Hosting
	clk     *clock.Fake
}

func newGitDoorWorld(t *testing.T) *gitDoorWorld {
	t.Helper()
	started := moduletest.Start(t, gitmodule.Module{})
	man := gitmodule.Module{}.Manifest()
	cell, url := wall.NewCellAt(t, wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	scope := wall.NewOrganization(t, cell, "acme")
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), started.Set.DeclareKinds(rec.Registry())); err != nil {
		t.Fatal(err)
	}
	units := wall.Checker(t, cell, man.Bookkeeping...)
	root := privateRoot(t)
	runner := &gitDoorRunner{setup: true}
	binary := testlib.NeedTool(t, "git")
	storage, err := role.NewStorage(t.Context(), root, binary, runner)
	if err != nil {
		t.Fatal(err)
	}
	hosting, err := gitmodule.NewOnDisk(gitmodule.Config{}, doorDisk{}, doorQueue{})
	if err != nil {
		t.Fatal(err)
	}
	parts := gitDoorParts{started: started.Started, cell: cell, rec: rec, units: units}
	return &gitDoorWorld{started: started, cell: cell, scope: scope, rec: rec, units: units, parts: parts, storage: storage,
		runner: runner, root: root, binary: binary, url: url, hosting: hosting, clk: clock.NewFake(time.Unix(1_700_000_000, 0))}
}

// handOver lets go of the world's own storage, which holds the root's lock: the listener the test starts opens the root itself, and one
// process holds a storage root. What the test made on disk before this stays; it makes no more through the world's storage after.
func (w *gitDoorWorld) handOver(t *testing.T) {
	t.Helper()
	if err := w.storage.Close(); err != nil {
		t.Fatal(err)
	}
}

// create makes both halves of the fixture: the module's database row and the role's repository on disk.
func (w *gitDoorWorld) create(t *testing.T, name string, visibility gitmodule.Visibility) gitmodule.Repository {
	t.Helper()
	var made gitmodule.Repository
	units := worktest.Units{Module: gitmodule.Name, Recorder: w.rec, Checker: w.units}
	ctx := actortest.User(t.Context(), uuid.New(), uuid.New())
	if err := units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error {
		var err error
		made, err = w.hosting.Create(ctx, u, gitmodule.NewRepository{Name: name})
		if err == nil && visibility != gitmodule.Private {
			made, err = w.hosting.SetVisibility(ctx, u, made.ID, made.Version, visibility)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	w.runner.set(true, nil)
	if err := w.storage.Create(t.Context(), w.scope.Organization().ID(), made.ID, made.DefaultBranch); err != nil {
		t.Fatal(err)
	}
	w.runner.set(false, nil)
	return made
}

func (w *gitDoorWorld) setVisibility(parent context.Context, r gitmodule.Repository, visibility gitmodule.Visibility) error {
	units := worktest.Units{Module: gitmodule.Name, Recorder: w.rec, Checker: w.units}
	ctx := actortest.User(parent, uuid.New(), uuid.New())
	return units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.hosting.SetVisibility(ctx, u, r.ID, r.Version, visibility)
		return err
	})
}

func (w *gitDoorWorld) wrap(t *testing.T, authn api.TransportAuthenticator, authz api.Authorizer) func(*role.Server) (http.Handler, error) {
	t.Helper()
	return w.wrapTune(t, authn, authz, nil)
}

func (w *gitDoorWorld) wrapTune(t *testing.T, authn api.TransportAuthenticator, authz api.Authorizer,
	tune func(*api.TransportConfig),
) func(*role.Server) (http.Handler, error) {
	t.Helper()
	return func(srv *role.Server) (http.Handler, error) {
		return tuneGitDoor(w.parts, authn, authz, w.clk, srv, tune)
	}
}

func (w *gitDoorWorld) server(t *testing.T, authn api.TransportAuthenticator, authz api.Authorizer,
	tune func(*api.TransportConfig),
) http.Handler {
	t.Helper()
	return w.serverWith(t, w.wrapTune(t, authn, authz, tune))
}

func (w *gitDoorWorld) serverWith(t *testing.T, wrap func(*role.Server) (http.Handler, error)) http.Handler {
	t.Helper()
	life, cancel := context.WithCancel(t.Context())
	srv, err := role.NewServer(role.Config{Storage: w.storage, Authorizer: gitAuthorizer{}, Gate: role.NewNameGate(w.storage),
		Context: life, Clock: w.clk, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cancel()
		ctx, done := context.WithTimeout(t.Context(), 5*time.Second)
		defer done()
		if waitErr := srv.Wait(ctx); waitErr != nil && !errors.Is(waitErr, context.Canceled) {
			t.Errorf("waiting for the role server: %v", waitErr)
		}
	})
	door, err := wrap(srv)
	if err != nil {
		t.Fatal(err)
	}
	return gitRoutes(door, w.clk, slog.New(slog.DiscardHandler), mustNetwork(t, nil))
}

func (w *gitDoorWorld) handler(t *testing.T) http.Handler {
	return w.server(t, nil, api.DenyAll(), nil)
}

func transportResponse(t *testing.T, h http.Handler, method, target, body string, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

func transportRequest(t *testing.T, h http.Handler, method, target, body string, header map[string]string) (int, string) {
	t.Helper()
	res := transportResponse(t, h, method, target, body, header)
	return res.Code, res.Body.String()
}

func TestAnonymousPublicFetchEndsItsUnitBeforeTheFakeRunnerStreams(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	watch := testlib.Watch(t, w.url)
	w.runner.set(false, func(ctx context.Context, p role.Process) error {
		if watch.IdleInTransaction(ctx) {
			return errors.New("a database transaction is still held while Git streams")
		}
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	h := w.handler(t)
	status, body := transportRequest(t, h, http.MethodGet, host+"/acme/open/info/refs?service=git-upload-pack", "", nil)
	if status != http.StatusOK || !strings.Contains(body, "# service=git-upload-pack") {
		t.Fatalf("the public advertisement answered %d %q", status, body)
	}
	status, body = transportRequest(t, h, http.MethodPost, host+"/acme/open.git/git-upload-pack", "0000",
		map[string]string{"Content-Type": "application/x-git-upload-pack-request"})
	if status != http.StatusOK || w.runner.runs.Load() != 2 {
		t.Fatalf("the public fetch answered %d %q after %d runs", status, body, w.runner.runs.Load())
	}
}

func transportResponseReader(t *testing.T, h http.Handler, method, target string, body io.Reader, size int64, header map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, target, body)
	req.ContentLength = size
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, req)
	return res
}

// firstReadHook calls hook once, during the first read of a request body.
type firstReadHook struct {
	r     io.Reader
	hook  func()
	fired bool
}

func (r *firstReadHook) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if !r.fired {
		r.fired = true
		r.hook()
	}
	return n, err
}

// eofHook calls hook once, during the first read that finds the body at its end, after the push head has been read.
type eofHook struct {
	r     io.Reader
	hook  func()
	fired bool
}

func (r *eofHook) Read(p []byte) (int, error) {
	n, err := r.r.Read(p)
	if err == io.EOF && !r.fired {
		r.fired = true
		r.hook()
	}
	return n, err
}

func TestAVisibilityChangePastTheDecisionStartBoundIsRefusedLikeAMissingRepository(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	flipCtx, endFlip := context.WithTimeout(context.Background(), 5*time.Second)
	defer endFlip()
	var flipErr error
	decisions := 0
	tune := func(cfg *api.TransportConfig) {
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			decisions++
			id, version, allowed, err := decide(ctx, u, name, operation, authorize)
			if err == nil && allowed {
				err = work.AfterCommit(u, func() {
					flipErr = w.setVisibility(flipCtx, made, gitmodule.Private)
					w.clk.Advance(6 * time.Second)
				})
			}
			return id, version, allowed, err
		}
	}
	h := w.server(t, nil, api.DenyAll(), tune)
	body := "0000"
	expired := transportResponse(t, h, http.MethodPost, host+"/acme/open/git-upload-pack", body,
		map[string]string{"Content-Type": "application/x-git-upload-pack-request"})
	decided := decisions
	missing := transportResponse(t, h, http.MethodPost, host+"/acme/missing/git-upload-pack", body,
		map[string]string{"Content-Type": "application/x-git-upload-pack-request"})
	if expired.Code != http.StatusUnauthorized || expired.Body.String() != missing.Body.String() || expired.Header().Get("WWW-Authenticate") != missing.Header().Get("WWW-Authenticate") {
		t.Fatalf("revoked decision: %d %q %#v; missing: %d %q %#v", expired.Code, expired.Body, expired.Header(), missing.Code, missing.Body, missing.Header())
	}
	if flipErr != nil {
		t.Fatalf("changing visibility after the decide commit: %v", flipErr)
	}
	if decided != 2 {
		t.Fatalf("the stale decision reached the Authorizer %d times, want a fresh decision", decided)
	}
	if w.runner.runs.Load() != 0 {
		t.Fatal("Git started with an expired decision")
	}
}

func TestASlowPublicFetchPastTheStartBoundIsRefreshedAndServed(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	decisions := 0
	tune := func(cfg *api.TransportConfig) {
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			decisions++
			return decide(ctx, u, name, operation, authorize)
		}
	}
	h := w.server(t, nil, api.DenyAll(), tune)
	body := "0000"
	slow := &firstReadHook{r: strings.NewReader(body), hook: func() { w.clk.Advance(6 * time.Second) }}
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/open/git-upload-pack", slow, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-upload-pack-request"})
	if res.Code != http.StatusOK || w.runner.runs.Load() != 1 || decisions != 2 {
		t.Fatalf("the slow public fetch answered %d %q after %d runs and %d decisions", res.Code, res.Body.String(), w.runner.runs.Load(), decisions)
	}
}

func TestTimeSpentDecidingCountsTowardTheStartBound(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	decisions := 0
	tune := func(cfg *api.TransportConfig) {
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			decisions++
			if decisions == 1 {
				w.clk.Advance(4 * time.Second)
			}
			return decide(ctx, u, name, operation, authorize)
		}
	}
	h := w.server(t, nil, api.DenyAll(), tune)
	body := "0000"
	slow := &firstReadHook{r: strings.NewReader(body), hook: func() { w.clk.Advance(1 * time.Second) }}
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/open/git-upload-pack", slow, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-upload-pack-request"})
	if res.Code != http.StatusOK || res.Body.String() != "0000" || w.runner.runs.Load() != 1 || decisions != 2 {
		t.Fatalf("a fetch whose decision took four seconds and whose body took one answered %d %q after %d runs and %d decisions",
			res.Code, res.Body.String(), w.runner.runs.Load(), decisions)
	}
}

type countingAuthorizer struct {
	inner api.Authorizer
	calls atomic.Int64
}

func (a *countingAuthorizer) Authorize(ctx context.Context, req api.AuthzRequest) error {
	a.calls.Add(1)
	return a.inner.Authorize(ctx, req)
}

func TestASlowFetchThroughMakeGitDoorPastTheStartBoundIsRefreshedAndServed(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "private", gitmodule.Private)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	authz := &countingAuthorizer{inner: readPermission{}}
	h := w.serverWith(t, func(srv *role.Server) (http.Handler, error) {
		return makeGitDoor(w.parts, gitDoorAuthn{}, authz, w.clk, srv)
	})
	body := "0000"
	slow := &firstReadHook{r: strings.NewReader(body), hook: func() { w.clk.Advance(6 * time.Second) }}
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/private/git-upload-pack", slow, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-upload-pack-request", "Authorization": "test-only-not-a-secret"})
	if res.Code != http.StatusOK || res.Body.String() != "0000" || w.runner.runs.Load() != 1 || authz.calls.Load() != 2 {
		t.Fatalf("the slow fetch through makeGitDoor answered %d %q after %d runs and %d authorizations",
			res.Code, res.Body.String(), w.runner.runs.Load(), authz.calls.Load())
	}
}

type failingAfterFirstAuthorizer struct {
	inner api.Authorizer
	calls atomic.Int64
}

func (a *failingAfterFirstAuthorizer) Authorize(ctx context.Context, req api.AuthzRequest) error {
	if a.calls.Add(1) > 1 {
		return errors.New("the authorizer is unavailable")
	}
	return a.inner.Authorize(ctx, req)
}

func TestARefreshThatFailsIsRefusedLikeTheStart(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "private", gitmodule.Private)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	authz := &failingAfterFirstAuthorizer{inner: readPermission{}}
	h := w.serverWith(t, func(srv *role.Server) (http.Handler, error) {
		return makeGitDoor(w.parts, gitDoorAuthn{}, authz, w.clk, srv)
	})
	body := "0000"
	slow := &firstReadHook{r: strings.NewReader(body), hook: func() { w.clk.Advance(6 * time.Second) }}
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/private/git-upload-pack", slow, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-upload-pack-request", "Authorization": "test-only-not-a-secret"})
	want := "Access to this repository could not be checked just now. Try again in a minute.\n"
	if res.Code != http.StatusServiceUnavailable || res.Body.String() != want || w.runner.runs.Load() != 0 || authz.calls.Load() != 2 {
		t.Fatalf("the failed refresh answered %d %q after %d runs and %d authorizations",
			res.Code, res.Body.String(), w.runner.runs.Load(), authz.calls.Load())
	}
}

func TestARefreshedDecisionForAnotherRepositoryIsRefusedBeforeGit(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	other := uuid.New()
	var decisions atomic.Int64
	tune := func(cfg *api.TransportConfig) {
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			n := decisions.Add(1)
			id, version, allowed, err := decide(ctx, u, name, operation, authorize)
			if n == 2 && err == nil && allowed {
				id = other
			}
			return id, version, allowed, err
		}
	}
	h := w.server(t, nil, api.DenyAll(), tune)
	body := "0000"
	slow := &firstReadHook{r: strings.NewReader(body), hook: func() { w.clk.Advance(6 * time.Second) }}
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/open/git-upload-pack", slow, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-upload-pack-request"})
	want := "Access to this repository could not be checked just now. Try again in a minute.\n"
	if res.Code != http.StatusServiceUnavailable || res.Body.String() != want || w.runner.runs.Load() != 0 || decisions.Load() != 2 {
		t.Fatalf("the changed refresh answered %d %q after %d runs and %d decisions",
			res.Code, res.Body.String(), w.runner.runs.Load(), decisions.Load())
	}
}

func TestAStagedPushPastTheStartBoundIsRefreshedAndServed(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n")+"0000")
		return err
	})
	body := pushBody("refs/heads/topic")
	reader := &eofHook{r: strings.NewReader(body), hook: func() { w.clk.Advance(6 * time.Second) }}
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, allowPush)
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", reader, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "ERR") || w.runner.runs.Load() != 1 {
		t.Fatalf("the staged push answered %d %q after %d runs", res.Code, res.Body.String(), w.runner.runs.Load())
	}
}

func TestAStagedPushWhoseAccessIsRevokedDuringStagingIsRefusedBeforeGit(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n")+"0000")
		return err
	})
	permission := &togglePushPermission{}
	permission.allow.Store(true)
	decisions := 0
	tune := func(cfg *api.TransportConfig) {
		cfg.PushEnabled = true
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			decisions++
			return decide(ctx, u, name, operation, authorize)
		}
	}
	var hookErr error
	body := pushBody("refs/heads/topic")
	reader := &eofHook{r: strings.NewReader(body), hook: func() {
		hookErr = w.setVisibility(t.Context(), made, gitmodule.Private)
		permission.allow.Store(false)
		w.clk.Advance(6 * time.Second)
	}}
	h := w.server(t, gitDoorAuthn{}, permission, tune)
	before := doorRefs(t, w, w.scope.Organization().ID(), made.ID)
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", reader, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "ERR Repository not found") {
		t.Fatalf("the revoked staged push answered %d %q", res.Code, res.Body.String())
	}
	if hookErr != nil {
		t.Fatalf("revoking access during staging: %v", hookErr)
	}
	if decisions != 2 {
		t.Fatalf("the stale push decision reached the Authorizer %d times, want a fresh decision", decisions)
	}
	if w.runner.runs.Load() != 0 {
		t.Fatal("Git started after the fresh decision refused the push")
	}
	if entries := pushEntries(w.rec.Entries()); len(entries) != 0 {
		t.Fatalf("a refused push left %d ledger entries", len(entries))
	}
	if after := doorRefs(t, w, w.scope.Organization().ID(), made.ID); after != before {
		t.Fatalf("the refs changed from %q to %q", before, after)
	}
}

func TestARefreshedPushDecisionRecordsThePushUnderItsFreshVersion(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n")+"0000")
		return err
	})
	var versions []int64
	decisions := 0
	tune := func(cfg *api.TransportConfig) {
		cfg.PushEnabled = true
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			decisions++
			id, version, allowed, err := decide(ctx, u, name, operation, authorize)
			versions = append(versions, version)
			return id, version, allowed, err
		}
	}
	var hookErr error
	body := pushBody("refs/heads/topic")
	reader := &eofHook{r: strings.NewReader(body), hook: func() {
		hookErr = w.setVisibility(t.Context(), made, gitmodule.Private)
		w.clk.Advance(6 * time.Second)
	}}
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, tune)
	res := transportResponseReader(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", reader, int64(len(body)),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	if res.Code != http.StatusOK || strings.Contains(res.Body.String(), "ERR") || w.runner.runs.Load() != 1 {
		t.Fatalf("the refreshed push answered %d %q after %d runs", res.Code, res.Body.String(), w.runner.runs.Load())
	}
	if hookErr != nil {
		t.Fatalf("changing the repository during staging: %v", hookErr)
	}
	if decisions != 2 || len(versions) != 2 || versions[0] == versions[1] {
		t.Fatalf("the re-decided push saw versions %v over %d decisions, want a changed version", versions, decisions)
	}
	entries := pushEntries(w.rec.Entries())
	if len(entries) != 1 || decodePushRef(t, entryFacts(t, entries[0])) != "refs/heads/topic" {
		t.Fatalf("the refreshed push recorded %+v", entries)
	}
}

type togglePushPermission struct{ allow atomic.Bool }

func (p *togglePushPermission) Authorize(_ context.Context, req api.AuthzRequest) error {
	if req.Principal == gitDoorPrincipal && req.Permission == "git.push" && p.allow.Load() {
		return nil
	}
	return api.ErrDenied
}

func doorRefs(t *testing.T, w *gitDoorWorld, org, repo uuid.UUID) string {
	t.Helper()
	dir := filepath.Join(w.root, "repositories", org.String(), repo.String()[len(repo.String())-2:], repo.String()+".git")
	res, err := proc.Run(t.Context(), proc.Command{Program: w.binary, Args: []string{"--git-dir=" + dir, "for-each-ref"},
		Env: []string{"PATH=" + filepath.Dir(w.binary), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("listing the refs: %v\n%s%s", err, res.Stdout, res.Stderr)
	}
	return string(res.Stdout)
}

func TestAVisibilityChangeAfterTheRunnerStartedDoesNotRevokeTheStream(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(ctx context.Context, p role.Process) error {
		if err := w.setVisibility(ctx, made, gitmodule.Private); err != nil {
			return err
		}
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	status, body := transportRequest(t, w.handler(t), http.MethodGet, host+"/acme/open/info/refs?service=git-upload-pack", "", nil)
	if status != http.StatusOK || !strings.Contains(body, "# service=git-upload-pack") || w.runner.runs.Load() != 1 {
		t.Fatalf("the started stream did not complete: %d %q, %d runs", status, body, w.runner.runs.Load())
	}
}

func TestAnOnDiskRepositoryThatIsGoneBeforeStartIsRefusedWithoutRunningGit(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	if err := w.storage.Delete(t.Context(), w.scope.Organization().ID(), made.ID); err != nil {
		t.Fatal(err)
	}
	status, body := transportRequest(t, w.handler(t), http.MethodGet, host+"/acme/open/info/refs?service=git-upload-pack", "", nil)
	// The record says it is there, so whoever may read it is told to try again: it may still be being made.
	if status != http.StatusServiceUnavailable || !strings.Contains(body, "being made") || w.runner.runs.Load() != 0 {
		t.Fatalf("the missing on-disk repository answered %d %q, %d runs", status, body, w.runner.runs.Load())
	}
	// Whoever may not read it is told nothing of that.
	closed := w.create(t, "closed", gitmodule.Private)
	if err := w.storage.Delete(t.Context(), w.scope.Organization().ID(), closed.ID); err != nil {
		t.Fatal(err)
	}
	status, body = transportRequest(t, w.handler(t), http.MethodGet, host+"/acme/closed/info/refs?service=git-upload-pack", "", nil)
	never, neverBody := transportRequest(t, w.handler(t), http.MethodGet, host+"/acme/never-made/info/refs?service=git-upload-pack", "", nil)
	if status == http.StatusServiceUnavailable || status != never || body != neverBody {
		t.Errorf("a private repository that is not on disk answered %d %q, one that never was %d %q", status, body, never, neverBody)
	}
}

func TestAnOldPublicMarkOnDiskDoesNotGrantAPrivateRepository(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "private", gitmodule.Private)
	dir := filepath.Join(w.root, "visibility", w.scope.Organization().ID().String())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, made.ID.String()), []byte("public\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	status, body := transportRequest(t, w.handler(t), http.MethodGet, host+"/acme/private/info/refs?service=git-upload-pack", "", nil)
	if status != http.StatusUnauthorized || !strings.Contains(body, "Authentication is required") || w.runner.runs.Load() != 0 {
		t.Fatalf("the old public mark granted a read: %d %q, %d runs", status, body, w.runner.runs.Load())
	}
}

func TestADeletingOrganizationIsAnsweredExactlyLikeAnUnknownSlug(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	if _, err := w.cell.BeginDeletion(t.Context(), w.scope.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	h := w.handler(t)
	for _, c := range []struct {
		name, method, tail, body, contentType string
	}{
		{"advertisement", http.MethodGet, "/info/refs?service=git-upload-pack", "", ""},
		{"transfer", http.MethodPost, "/git-upload-pack", "0000", "application/x-git-upload-pack-request"},
	} {
		var header map[string]string
		if c.contentType != "" {
			header = map[string]string{"Content-Type": c.contentType}
		}
		gone := transportResponse(t, h, c.method, host+"/acme/open"+c.tail, c.body, header)
		unknown := transportResponse(t, h, c.method, host+"/unknown/open"+c.tail, c.body, header)
		if gone.Code != unknown.Code || gone.Body.String() != unknown.Body.String() || gone.Header().Get("Content-Type") != unknown.Header().Get("Content-Type") || gone.Header().Get("WWW-Authenticate") != unknown.Header().Get("WWW-Authenticate") {
			t.Errorf("%s: deleting answered %d %q %#v; unknown answered %d %q %#v", c.name, gone.Code, gone.Body, gone.Header(), unknown.Code, unknown.Body, unknown.Header())
		}
	}
}

func TestACookieIsRefusedOnTheTransportEvenForAPublicRepository(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	status, body := transportRequest(t, w.handler(t), http.MethodGet, host+"/acme/open/info/refs?service=git-upload-pack", "",
		map[string]string{"Cookie": "launchway_person=test-only-not-a-secret"})
	if status != http.StatusForbidden || !strings.Contains(body, "Cookies are not accepted") || w.runner.runs.Load() != 0 {
		t.Fatalf("a cookie-bearing request answered %d %q, %d runs", status, body, w.runner.runs.Load())
	}
}

type allowTransportPermissions struct{}

func (allowTransportPermissions) Authorize(context.Context, api.AuthzRequest) error { return nil }

func allowPush(cfg *api.TransportConfig) { cfg.PushEnabled = true }

func TestAnonymousReceiveIsRefusedBeforeGitRuns(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	// Even a permission hook that allows everything cannot turn the zero principal into a pusher.
	h := w.server(t, nil, allowTransportPermissions{}, allowPush)
	status, body := transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", "0000",
		map[string]string{"Content-Type": "application/x-git-receive-pack-request"})
	if status != http.StatusUnauthorized || !strings.Contains(body, "Authentication is required") || w.runner.runs.Load() != 0 {
		t.Fatalf("anonymous receive answered %d %q, %d runs", status, body, w.runner.runs.Load())
	}
}

var gitDoorPrincipal = api.Principal{ID: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"), Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")}

type gitDoorAuthn struct{}

func (gitDoorAuthn) AuthenticateTransport(_ context.Context, authorization string) (api.Principal, error) {
	if authorization == "test-only-not-a-secret" {
		return gitDoorPrincipal, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

type resolverSpy struct{ calls int }

func (s *resolverSpy) Organization(context.Context, string) (tenancy.Organization, error) {
	s.calls++
	return tenancy.Organization{}, errors.New("the resolver was called")
}

func (*resolverSpy) Scope(org tenancy.Organization) tenancy.Scope { return admin.OrgScope(org) }

func TestAProtocolRejectionNeverReachesTheOrganizationResolver(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	resolver := &resolverSpy{}
	tune := func(cfg *api.TransportConfig) { cfg.Organizations = resolver }
	h := w.server(t, nil, api.DenyAll(), tune)
	status, _ := transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", "0000",
		map[string]string{"Content-Type": "text/plain"})
	if status != http.StatusUnsupportedMediaType || resolver.calls != 0 {
		t.Fatalf("the rejection answered %d and resolved %d Organizations", status, resolver.calls)
	}
}

func TestInvalidOrganizationAndRepositoryNamesNeverReachTheResolver(t *testing.T) {
	w := newGitDoorWorld(t)
	resolver := &resolverSpy{}
	h := w.server(t, nil, api.DenyAll(), func(cfg *api.TransportConfig) { cfg.Organizations = resolver })
	for _, target := range []string{
		host + "/Acme/open/info/refs?service=git-upload-pack",
		host + "/ab/open/info/refs?service=git-upload-pack",
		host + "/../open/info/refs?service=git-upload-pack",
		host + "/acme/../info/refs?service=git-upload-pack",
		host + "/acme/con/info/refs?service=git-upload-pack",
	} {
		status, _ := transportRequest(t, h, http.MethodGet, target, "", nil)
		if status != http.StatusBadRequest {
			t.Errorf("%s answered %d", target, status)
		}
	}
	if resolver.calls != 0 {
		t.Fatalf("an invalid name reached the resolver %d times", resolver.calls)
	}
}

type pushPermission struct{}

func (pushPermission) Authorize(_ context.Context, req api.AuthzRequest) error {
	if req.Principal == gitDoorPrincipal && req.Permission == "git.push" {
		return nil
	}
	return api.ErrDenied
}

func TestASuspendedOrganizationCannotStartAReceive(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	if _, err := w.cell.Suspend(t.Context(), w.scope.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	decisions := 0
	tune := func(cfg *api.TransportConfig) {
		cfg.PushEnabled = true
		decide := cfg.Decide
		cfg.Decide = func(ctx context.Context, u *work.Unit, name, operation string, authorize func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			decisions++
			return decide(ctx, u, name, operation, authorize)
		}
	}
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, tune)
	header := map[string]string{"Authorization": "test-only-not-a-secret"}
	status, body := transportRequest(t, h, http.MethodGet, host+"/acme/open/info/refs?service=git-receive-pack", "", header)
	if status != http.StatusNotFound || !strings.Contains(body, "Repository not found") {
		t.Fatalf("a suspended receive advertisement answered %d %q", status, body)
	}
	header["Content-Type"] = "application/x-git-receive-pack-request"
	status, body = transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", pushBody("refs/heads/topic"), header)
	if status != http.StatusOK || !strings.Contains(body, "ERR Repository not found") || decisions != 0 || w.runner.runs.Load() != 0 {
		t.Fatalf("a suspended receive answered %d %q, %d decisions, %d runs", status, body, decisions, w.runner.runs.Load())
	}
}

type readPermission struct{}

func (readPermission) Authorize(_ context.Context, req api.AuthzRequest) error {
	if req.Principal == gitDoorPrincipal && req.Permission == "git.read" {
		return nil
	}
	return api.ErrDenied
}

func TestAReaderWithoutPushPermissionIsToldTheyMayReadButNotWrite(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "private", gitmodule.Private)
	h := w.server(t, gitDoorAuthn{}, readPermission{}, allowPush)
	status, body := transportRequest(t, h, http.MethodPost, host+"/acme/private/git-receive-pack", pushBody("refs/heads/topic"),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	if status != http.StatusOK || !strings.Contains(body, "may read this repository but not push") || w.runner.runs.Load() != 0 {
		t.Fatalf("a reader's push answered %d %q, %d runs", status, body, w.runner.runs.Load())
	}
}

// A door with no authenticator knows no caller but the anonymous one, so it refuses every receive, whatever its Authorizer would say;
// with an authenticator, receive is decided for each request by the Authorizer alone (the reader's push above is refused by it).
func TestAReceiveIsRefusedByADoorWithNoAuthenticatorWhateverTheAuthorizerSays(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	h := w.server(t, nil, pushPermission{}, nil)
	header := map[string]string{"Authorization": "test-only-not-a-secret"}
	status, body := transportRequest(t, h, http.MethodGet, host+"/acme/open/info/refs?service=git-receive-pack", "", header)
	if status != http.StatusUnauthorized || w.runner.runs.Load() != 0 {
		t.Fatalf("a receive advertisement at a door with no authenticator answered %d %q, %d runs", status, body, w.runner.runs.Load())
	}
	header["Content-Type"] = "application/x-git-receive-pack-request"
	status, body = transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", pushBody("refs/heads/topic"), header)
	if status != http.StatusUnauthorized && !strings.Contains(body, "ERR") || w.runner.runs.Load() != 0 {
		t.Fatalf("a receive at a door with no authenticator answered %d %q, %d runs", status, body, w.runner.runs.Load())
	}
}

// A door whose wiring switches receive off refuses it for a caller that holds the right, and runs nothing; the same caller's push is
// taken when the wiring leaves it on (TestAPrincipalHoldingPushStreamsAndRecordsTheAcknowledgedRef).
func TestAReceiveIsRefusedWhenTheWiringSwitchesPushOffEvenForACallerWithTheRight(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	off := func(cfg *api.TransportConfig) { cfg.PushEnabled = false }
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, off)
	status, body := transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", pushBody("refs/heads/topic"),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	if status == http.StatusOK && !strings.Contains(body, "ERR") || w.runner.runs.Load() != 0 || len(pushEntries(w.rec.Entries())) != 0 {
		t.Fatalf("a push with push switched off answered %d %q after %d runs", status, body, w.runner.runs.Load())
	}
}

// A push over SSH is held by the same switch as a push over HTTPS: a caller whose key was checked, and who holds the right, is still
// refused while the wiring has push off, and taken when it is on, by the same function.
func TestAReceiveOverSSHIsRefusedWhenTheWiringSwitchesPushOffAndTakenWhenItIsOn(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	who := func(context.Context, uuid.UUID) (api.Principal, error) { return gitDoorPrincipal, nil }
	for name, c := range map[string]struct {
		on   bool
		want uuid.UUID
	}{"push off": {false, uuid.NameSpaceOID}, "push on": {true, made.ID}} {
		on := func(cfg *api.TransportConfig) { cfg.PushEnabled = c.on }
		var resolver api.TransportResolver
		_ = w.serverWith(t, func(srv *role.Server) (http.Handler, error) {
			door, err := tuneGitDoor(w.parts, gitDoorAuthn{}, pushPermission{}, w.clk, srv, on)
			if r, ok := door.(api.TransportResolver); ok {
				resolver = r
			}
			return door, err
		})
		if resolver == nil {
			t.Fatal("the door does not resolve named requests")
		}
		call, err := resolver.ResolveNamed("acme", "open", api.TransportReceive, who)
		if err != nil {
			t.Fatal(err)
		}
		if got := call.Resolve(t.Context()); got.Err != nil || got.Repository != c.want {
			t.Errorf("%s: the repository of the decision is %v (error %v), want %v", name, got.Repository, got.Err, c.want)
		}
	}
}

func pushBody(ref string) string {
	old := strings.Repeat("0", 40)
	next := strings.Repeat("1", 40)
	line := old + " " + next + " " + ref + "\x00report-status\n"
	return fmt.Sprintf("%04x%s0000", len(line)+4, line)
}

func packet(text string) string { return fmt.Sprintf("%04x%s", len(text)+4, text) }

func TestAPrincipalHoldingPushStreamsAndRecordsTheAcknowledgedRef(t *testing.T) {
	w := newGitDoorWorld(t)
	made := w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n")+"0000")
		return err
	})
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, nil)
	status, body := transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", pushBody("refs/heads/topic"),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	if status != http.StatusOK {
		t.Fatalf("receive answered %d %q", status, body)
	}
	entries := pushEntries(w.rec.Entries())
	if len(entries) != 1 || entries[0].OrgID != w.scope.Organization().ID() || entries[0].Target.ID != made.ID || entries[0].Actor.Ref != gitDoorPrincipal.ID {
		t.Fatalf("the push entries are %+v", entries)
	}
	if got := entries[0].Actor; got.Kind != entry.ActorPerson || got.Via != entry.ViaToken || got.TokenRef != gitDoorPrincipal.TokenRef {
		t.Fatalf("the push is recorded as the act of %+v, want the person by the token", got)
	}
	facts := entryFacts(t, entries[0])
	if decodePushRef(t, facts) != "refs/heads/topic" || facts["old"] != strings.Repeat("0", 40) || facts["new"] != strings.Repeat("1", 40) {
		t.Fatalf("the recorded update is %+v", facts)
	}
}

func TestAnAbnormalEndAfterAnAcknowledgmentStillRecordsTheRef(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, packet("unpack ok\n")+packet("ok refs/heads/topic\n"))
		return errors.Join(err, errors.New("the fake process ended before its terminal report"))
	})
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, allowPush)
	_, _ = transportRequest(t, h, http.MethodPost, host+"/acme/open/git-receive-pack", pushBody("refs/heads/topic"),
		map[string]string{"Content-Type": "application/x-git-receive-pack-request", "Authorization": "test-only-not-a-secret"})
	entries := pushEntries(w.rec.Entries())
	if len(entries) != 1 || decodePushRef(t, entryFacts(t, entries[0])) != "refs/heads/topic" {
		t.Fatalf("an abnormal end lost the acknowledged ref: %+v", entries)
	}
}

func entryFacts(t *testing.T, row entry.Row) map[string]any {
	t.Helper()
	var facts map[string]any
	if err := json.Unmarshal(row.Facts, &facts); err != nil {
		t.Fatal(err)
	}
	return facts
}

func decodePushRef(t *testing.T, facts map[string]any) string {
	t.Helper()
	if facts["ref_encoding"] != "base64url" {
		t.Fatalf("the ref encoding is %v, want base64url", facts["ref_encoding"])
	}
	var encoded strings.Builder
	for i := range 6 {
		key := fmt.Sprintf("ref_%d", i+1)
		part, ok := facts[key].(string)
		if !ok {
			t.Fatalf("the ref part %s is not a string", key)
		}
		encoded.WriteString(part)
	}
	raw, err := base64.RawURLEncoding.DecodeString(encoded.String())
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func pushEntries(rows []entry.Row) []entry.Row {
	var out []entry.Row
	for _, row := range rows {
		if row.Kind == gitmodule.KindPushRefUpdated {
			out = append(out, row)
		}
	}
	return out
}

func TestTheDecideUnitHasItsOwnDeadline(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	tune := func(cfg *api.TransportConfig) {
		cfg.DecideTimeout = 20 * time.Millisecond
		cfg.Decide = func(ctx context.Context, _ *work.Unit, _, _ string, _ func(context.Context, string) error) (uuid.UUID, int64, bool, error) {
			<-ctx.Done()
			return uuid.Nil, 0, false, ctx.Err()
		}
	}
	h := w.server(t, nil, api.DenyAll(), tune)
	status, body := transportRequest(t, h, http.MethodGet, host+"/acme/open/info/refs?service=git-upload-pack", "", nil)
	if status != http.StatusServiceUnavailable || w.runner.runs.Load() != 0 {
		t.Fatalf("a decide past its deadline answered %d %q and ran %d processes", status, body, w.runner.runs.Load())
	}
}

func TestAnAuthenticatedPrivateAndMissingRepositoryAreBothNotFound(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "private", gitmodule.Private)
	h := w.server(t, gitDoorAuthn{}, pushPermission{}, nil)
	header := map[string]string{"Authorization": "test-only-not-a-secret"}
	a, ba := transportRequest(t, h, http.MethodGet, host+"/acme/private/info/refs?service=git-upload-pack", "", header)
	b, bb := transportRequest(t, h, http.MethodGet, host+"/acme/missing/info/refs?service=git-upload-pack", "", header)
	if a != http.StatusNotFound || a != b || ba != bb {
		t.Fatalf("private answered %d %q and missing %d %q", a, ba, b, bb)
	}
}

func TestTheOuterWrapperChecksTheEscapedPathBeforeItsDecodedPrefix(t *testing.T) {
	called := false
	h := gitRoutes(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusOK)
	}), gitDoorClock{}, slog.New(slog.DiscardHandler), mustNetwork(t, nil))
	for _, target := range []string{host + "/%2F/acme/open/info/refs", host + "/%2e%2e/acme/open/info/refs", host + "/%252e%252e/open/info/refs"} {
		status, _ := transportRequest(t, h, http.MethodGet, target, "", nil)
		if status != http.StatusBadRequest {
			t.Errorf("%s answered %d", target, status)
		}
	}
	if called {
		t.Fatal("an escaped path reached the inner handler")
	}
}

func TestTheWrapperRefusesEscapedMountAndPathFormsBeforeRewriting(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	h := w.handler(t)
	for _, target := range []string{
		host + "/%2F/acme/open/info/refs?service=git-upload-pack",
		host + "/acme/%2e%2e/info/refs?service=git-upload-pack",
		host + "/acme/%252e%252e/info/refs?service=git-upload-pack",
	} {
		status, body := transportRequest(t, h, http.MethodGet, target, "", nil)
		if status != http.StatusBadRequest || w.runner.runs.Load() != 0 {
			t.Errorf("%s answered %d %q", target, status, body)
		}
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

var listenerAddress = regexp.MustCompile(`address=(?:"([^"]+)"|([^\s]+))`)

func startTestListener(t *testing.T, w *gitDoorWorld, root string, runner role.Runner) string {
	t.Helper()
	w.handOver(t)
	var log lockedBuffer
	wrap := func(srv *role.Server) (http.Handler, error) {
		return tuneGitDoor(w.parts, nil, api.DenyAll(), gitDoorClock{}, srv, nil)
	}
	stop, err := startGit(t.Context(), slog.New(slog.NewTextHandler(&log, nil)), gitDoorClock{},
		gitArgs{listen: "127.0.0.1:0", root: root, binary: w.binary}, runner, wrap)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if err := stop(ctx); err != nil && !errors.Is(err, context.Canceled) {
			t.Errorf("stopping the test listener: %v", err)
		}
		if t.Failed() {
			t.Logf("listener log: %s", log.String())
		}
	})
	match := listenerAddress.FindStringSubmatch(log.String())
	if match == nil {
		t.Fatalf("the listener log has no address: %q", log.String())
	}
	if match[1] != "" {
		return match[1]
	}
	return match[2]
}

func socketResponse(t *testing.T, conn net.Conn, method, target string) *http.Response {
	t.Helper()
	return socketResponseWith(t, conn, method, target, "")
}

// socketResponseWith is socketResponse with extra header lines, each ending in a carriage return and a line feed.
func socketResponseWith(t *testing.T, conn net.Conn, method, target, headers string) *http.Response {
	t.Helper()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := fmt.Fprintf(conn, "%s %s HTTP/1.1\r\nHost: transport.test\r\n%s\r\n", method, target, headers); err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, "http://transport.test"+target, nil)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.ReadResponse(bufio.NewReader(conn), req)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestAnAnonymousGitCloneOfAPublicRepositoryWorksThroughTheRealListener(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(true, nil)
	address := startTestListener(t, w, w.root, w.runner)
	destination := filepath.Join(t.TempDir(), "copy")
	_, err := proc.Run(t.Context(), proc.Command{Program: w.binary, Args: []string{"clone", "--quiet", "http://" + address + "/acme/open.git", destination},
		Env: []string{"PATH=" + filepath.Dir(w.binary), "HOME=" + t.TempDir(), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}, Timeout: 20 * time.Second})
	if err != nil {
		t.Fatalf("anonymous clone through the door: %v", err)
	}
	if info, err := os.Stat(destination); err != nil || !info.IsDir() {
		t.Fatalf("the clone left no working directory: %v", err)
	}
}

func TestARealListenerServesPublicFetchThroughTheDoorAndFakeRunner(t *testing.T) {
	w := newGitDoorWorld(t)
	w.create(t, "open", gitmodule.Public)
	w.runner.set(false, func(_ context.Context, p role.Process) error {
		_, err := io.WriteString(p.Stdout, "0000")
		return err
	})
	address := startTestListener(t, w, w.root, w.runner)
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("closing the test connection: %v", closeErr)
		}
	}()
	res := socketResponse(t, conn, http.MethodGet, "/acme/open/info/refs?service=git-upload-pack")
	defer func() {
		if closeErr := res.Body.Close(); closeErr != nil {
			t.Errorf("closing the response body: %v", closeErr)
		}
	}()
	if res.StatusCode != http.StatusOK || w.runner.runs.Load() != 1 {
		body, readErr := io.ReadAll(res.Body)
		if readErr != nil {
			t.Error(readErr)
		}
		t.Fatalf("the real listener answered %d %q after %d runs", res.StatusCode, body, w.runner.runs.Load())
	}
}

func TestAnEarlyRefusalOverARealSocketDoesNotDrainASlowBody(t *testing.T) {
	w := newGitDoorWorld(t)
	address := startTestListener(t, w, privateRoot(t), versionRunner{})
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("closing the test connection: %v", closeErr)
		}
	}()
	if err = conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, err = fmt.Fprintf(conn, "POST /gitx/acme/open/git-receive-pack HTTP/1.1\r\nHost: transport.test\r\nContent-Length: 1024\r\n\r\npartial")
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "http://transport.test/gitx/acme/open/git-receive-pack", nil)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	res, err := http.ReadResponse(reader, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadAll(res.Body); err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != http.StatusNotFound || !res.Close {
		t.Fatalf("the early refusal was %d, close %v", res.StatusCode, res.Close)
	}
	var one [1]byte
	if n, err := reader.Read(one[:]); n != 0 || !errors.Is(err, io.EOF) {
		t.Fatalf("the server kept draining the slow body: read %d, %v", n, err)
	}
}

// doorDisk and doorQueue are what the door tests give the module's work where the server gives it a disk and a queue: the tests of
// the door make the directories themselves (create), and what they look at is the decision, not the jobs.
type doorDisk struct{}

func (doorDisk) Ensure(context.Context, uuid.UUID, uuid.UUID, string) error  { return nil }
func (doorDisk) Remove(context.Context, uuid.UUID, uuid.UUID) error          { return nil }
func (doorDisk) Exists(uuid.UUID, uuid.UUID) (bool, error)                   { return true, nil }
func (doorDisk) Head(uuid.UUID, uuid.UUID) (string, error)                   { return "main", nil }
func (doorDisk) SetHead(context.Context, uuid.UUID, uuid.UUID, string) error { return nil }
func (doorDisk) List(uuid.UUID, int) ([]uuid.UUID, error)                    { return nil, nil }
func (doorDisk) SweepRemoved(int) (bool, error)                              { return false, nil }
func (doorDisk) Maintain(context.Context, uuid.UUID, uuid.UUID) error        { return nil }
func (doorDisk) RemoveOrganization(context.Context, uuid.UUID, int) (bool, error) {
	return true, nil
}

type doorQueue struct{}

func (doorQueue) EnqueueFor(context.Context, *work.Unit, string, any, ...jobs.Option) (jobs.JobID, error) {
	return jobs.JobID{}, nil
}

// Basic credentials are refused on a request that is not secure, and a request a trusted proxy carried over TLS is secure: the
// ingress ends TLS, so the proxy's word counts only from the networks the operator listed.
func TestBasicCredentialsPassWhenATrustedProxyEndedTLSAndOnlyThen(t *testing.T) {
	reached := 0
	inner := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached++; w.WriteHeader(http.StatusOK) })
	trusted := []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")} // the address httptest gives a request
	stranger := []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}
	basic := map[string]string{"Authorization": "Basic dXNlcjpwYXNz", "X-Forwarded-Proto": "https"}
	target := host + "/acme/open.git/info/refs?service=git-upload-pack"
	for name, tc := range map[string]struct {
		trusted []netip.Prefix
		header  map[string]string
		status  int
	}{
		"a trusted proxy says https":         {trusted, basic, http.StatusOK},
		"the same word from a stranger":      {stranger, basic, http.StatusBadRequest},
		"no proxy is trusted":                {nil, basic, http.StatusBadRequest},
		"a trusted proxy says http":          {trusted, map[string]string{"Authorization": "Basic dXNlcjpwYXNz", "X-Forwarded-Proto": "http"}, http.StatusBadRequest},
		"a trusted proxy and no credentials": {trusted, map[string]string{"X-Forwarded-Proto": "http"}, http.StatusOK},
	} {
		before := reached
		status, _ := transportRequest(t, gitRoutes(inner, gitDoorClock{}, slog.New(slog.DiscardHandler), mustNetwork(t, tc.trusted)), http.MethodGet, target, "", tc.header)
		if status != tc.status || (status == http.StatusOK) != (reached == before+1) {
			t.Errorf("%s: answered %d (reached %d), want %d", name, status, reached-before, tc.status)
		}
	}
}

func mustNetwork(t *testing.T, proxies []netip.Prefix) forwarded.Network {
	t.Helper()
	n, err := forwarded.New(chain(proxies))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// chain is one proxy of the given networks, or none.
func chain(networks []netip.Prefix) [][]netip.Prefix {
	if len(networks) == 0 {
		return nil
	}
	return [][]netip.Prefix{networks}
}
