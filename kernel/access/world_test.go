package access_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/objectblob"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider/idprovidertest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

const origin = "https://launchway.test"

// switchable is a key provider that can be made to fail, as a key service that cannot be reached.
type switchable struct {
	crypt.KeyProvider
	mu   sync.Mutex
	down bool
}

func (s *switchable) setDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

func (s *switchable) isDown() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.down
}

func (s *switchable) Wrap(ctx context.Context, ref crypt.KeyRef, key, bound []byte) ([]byte, error) {
	if s.isDown() {
		return nil, crypt.ErrKeyUnavailable
	}
	return s.KeyProvider.Wrap(ctx, ref, key, bound)
}

func (s *switchable) Unwrap(ctx context.Context, ref crypt.KeyRef, wrapped, bound []byte) ([]byte, error) {
	if s.isDown() {
		return nil, crypt.ErrKeyUnavailable
	}
	return s.KeyProvider.Unwrap(ctx, ref, wrapped, bound)
}

// lockedBuffer is a log that many goroutines write.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// server is one server of the installation: its key service, its identity part with its own memory, and its API.
type server struct {
	t       testing.TB
	svc     *access.Service
	queue   *stations.Queue
	waiters *stations.Waiters
	// pace is the beat of the heartbeat of the streams the server serves: one send on it is one beat of each.
	pace     chan struct{}
	keys     *crypt.Service
	cell     *wall.Cell
	srv      *api.Server
	provider *switchable
	pacer    *wait.FakePacer
	polls    chan error
	// backlogs receives what the server's loop tells its Backlog hook.
	backlogs chan access.NoticeBacklog
}

// world is an installation of one cell, whose servers share a database and a clock.
type world struct {
	// anonymousAtOnce is the server's cap on requests with no credential; zero is its default.
	anonymousAtOnce int
	// modules are served besides the identity part: a test's own.
	modules  []api.Module
	t        testing.TB
	repos    *fakeRepositories
	door     *directory.Door
	orgs     api.Organizations
	platform api.Platform
	clk      *clock.Fake
	logs     *lockedBuffer
	// url is the address of the cell's database, for a test that watches its sessions.
	url string
	// cell is the cell, for a test that suspends or deletes an Organization; rec is the ledger of the Organizations.
	cell *wall.Cell
	rec  *records.Recorder
	// blob stands for the blob service the objects Stations write are kept through.
	blob *objectblob.Blob
	// refuseAgents puts the rule that refuses an agent every decision around the server's Authorizer, as the server of the product has
	// it; a test that wants the identity part's own answers leaves it off.
	refuseAgents bool
	// orgGone, when set, is what finding an Organization by its id answers: one removed between two reads of the same request.
	orgGone atomic.Pointer[error]
	// idp is the OpenID Connect provider of a test that signs in through one, and idpHosts the hosts its servers allow inside.
	idp      *idprovidertest.Provider
	idpHosts []access.PrivateProvider
}

func (w *world) organizationByID(ctx context.Context, id uuid.UUID) (tenancy.Organization, error) {
	if err := w.orgGone.Load(); err != nil {
		return tenancy.Organization{}, *err
	}
	return w.cell.GetByID(ctx, id)
}

func newWorld(t testing.TB) *world {
	t.Helper()
	return newWorldWith(t, wall.Pool{})
}

// newWorldWith is newWorld with the pool of connections given (its participants and erase login are the world's own).
func newWorldWith(t testing.TB, size wall.Pool) *world {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC))
	size.Participants, size.Erase = []tenancy.Participant{access.Participant(clk)}, true
	cell, url := wall.NewCellWith(t, size)
	reg := entry.NewRegistry()
	if err := errors.Join(api.DeclareKinds(reg), access.DeclareKinds(reg)); err != nil {
		t.Fatal(err)
	}
	catalog := wall.NewOrganization(t, cell, "catalog")
	rec, err := records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return wall.InOrg(ctx, catalog, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(clk))
	if err != nil {
		t.Fatal(err)
	}
	blob := objectblob.New()
	blob.InTx = func(ctx context.Context, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return wall.InOrg(ctx, scope, tenancy.Options{}, fn)
	}
	return &world{
		repos: &fakeRepositories{gone: map[uuid.UUID]bool{}, trashed: map[uuid.UUID]bool{}}, t: t, door: directory.New(cell), orgs: api.CellOrganizations(cell), platform: api.CellPlatform(cell),
		clk: clk, logs: &lockedBuffer{}, url: url, cell: cell, rec: rec, blob: blob,
	}
}

// permissions is the catalogue of the contract the servers of a world serve.
func permissions(t testing.TB, modules ...api.Module) []contract.Permission {
	t.Helper()
	fragments := []contract.Fragment{api.CoreContract(), access.Fragment()}
	for _, m := range modules {
		fragments = append(fragments, m.Contract())
	}
	doc, err := contract.Merge(fragments[0], fragments[1:]...)
	if err != nil {
		t.Fatal(err)
	}
	return doc.Permissions()
}

// server starts a server of the installation.
func (w *world) server() *server {
	w.t.Helper()
	return w.serverRecording(w.rec)
}

// serverRecording starts a server of the installation whose identity part writes its entries through rec.
func (w *world) serverRecording(rec access.Recorder) *server {
	w.t.Helper()
	provider := &switchable{KeyProvider: crypttest.Ring(w.t)}
	keys := crypttest.NewWith(w.t, provider, w.clk, func(c *crypt.Config) { c.Directory = keystore.NewDirectory() })
	log := slog.New(slog.NewTextHandler(w.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	pacer := wait.NewFakePacer()
	polls, backlogs := make(chan error, 1), make(chan access.NoticeBacklog, 1)
	waiters := stations.NewWaiters(stations.WaitLimits{})
	queue, err := stations.New(stations.Config{Clock: w.clk, Recorder: rec, Wake: waiters.Wake, Keys: keys, ModuleKinds: map[string]string{"test.read": "git"}})
	if err != nil {
		w.t.Fatal(err)
	}
	limit := func(context.Context, tenancy.Tx, tenancy.Scope) (int64, error) { return 64, nil }
	objects, err := stations.NewObjects(stations.ObjectsConfig{Blob: w.blob, Clock: w.clk, Writes: map[string]map[string]stations.Write{"test.step": {
		"log":      {Module: "test", Name: "log", BlobKind: "test-log", Growing: true, MaxBytes: limit},
		"artifact": {Module: "test", Name: "artifact", BlobKind: "test-artifact", MaxBytes: limit},
	}}})
	if err != nil {
		w.t.Fatal(err)
	}
	var trust []httpclient.Option
	if w.idp != nil {
		trust = append(trust, httpclient.WithExtraRoots(w.idp.Roots()))
	}
	svc, err := access.New(access.Config{
		PrivateProviders: w.idpHosts, ProviderOptions: trust,
		Queue: queue, Objects: objects, Waiters: waiters, RoleEntries: true, Repositories: w.repos,
		Door: w.door, Keys: keys, Origin: origin, Cell: "wall", Clock: w.clk, Pacer: pacer, Logger: log, FallbackWait: time.Millisecond,
		Polled: func(err error) { polls <- err }, Backlog: func(b access.NoticeBacklog) { offer(backlogs, b) }, Recorder: rec, Organizations: w.orgs, OrganizationByID: w.organizationByID, Migrated: w.cell.Migrated, Permissions: permissions(w.t, w.modules...),
	})
	if err != nil {
		w.t.Fatal(err)
	}
	if err = svc.Provision(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	pace := make(chan struct{})
	authz := api.Authorizer(svc)
	if w.refuseAgents {
		authz = api.RefuseAgentDecisions(svc)
	}
	srv, err := api.NewServer(w.t.Context(), api.Config{
		Identity: svc, Modules: w.modules, Units: wall.Checker(w.t, w.cell), Authenticator: svc, Authorizer: authz, Organizations: w.orgs, Platform: w.platform,
		Recorder: w.rec, Crypt: keys, Clock: w.clk, Logger: log, DenialPacer: wait.NewFakePacer(), MaxAnonymousInFlight: w.anonymousAtOnce, Limiter: unhurried(w.clk), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Pause: func(ctx context.Context, _ time.Duration) error {
			select {
			case <-pace:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return &server{t: w.t, svc: svc, queue: queue, waiters: waiters, pace: pace, keys: keys, cell: w.cell, srv: srv, provider: provider, pacer: pacer, polls: polls, backlogs: backlogs}
}

// offer keeps the first state the loop tells until a test takes it, and drops the later ones, so a loop is never held.
func offer(backlogs chan access.NoticeBacklog, b access.NoticeBacklog) {
	select {
	case backlogs <- b:
	default:
	}
}

// run starts the server's reading of the feed, which ends with the test.
func (s *server) run() {
	s.t.Helper()
	ctx, cancel := context.WithCancel(s.t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.svc.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.t.Error(err)
		}
	}()
	s.t.Cleanup(func() { cancel(); <-done })
	for s.pacer.Beats() == 0 {
		runtime.Gosched()
	}
}

// tick moves the installation's time by a second: each running server reads the feed once, and the test waits for it.
func (w *world) tick(running ...*server) {
	w.t.Helper()
	w.clk.Advance(time.Second)
	for _, s := range running {
		s.pacer.Advance(time.Second)
		if err := <-s.polls; err != nil {
			w.t.Fatalf("a read of the feed failed: %v", err)
		}
	}
}

// cookie is a cookie as a browser sends it back: only its name and value travel.
func cookie(name, value string) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}
}

// browser holds the cookies one browser keeps for the installation.
type browser struct {
	cookies map[string]string
	address string
}

func newBrowser(address string) *browser {
	return &browser{cookies: map[string]string{}, address: address}
}

// reply is an answer of the API.
type reply struct {
	status  int
	body    []byte
	header  http.Header
	cookies []*http.Cookie
}

func (r reply) code(t testing.TB) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(r.body, &p); err != nil {
		return ""
	}
	return p.Code
}

// do sends a request as the browser: its cookies, and for a method that changes something the Origin and the CSRF header of the
// installation's pages, unless headers says otherwise (a header given an empty value is left out).
// slowBody is a body that takes its time: what happens meanwhile happens once the server has let the caller in and reads the body.
type slowBody struct {
	value     any
	meanwhile func()
}

type afterwards struct {
	io.Reader
	once      sync.Once
	meanwhile func()
}

func (a *afterwards) Read(p []byte) (int, error) {
	a.once.Do(a.meanwhile)
	return a.Reader.Read(p)
}

func (s *server) do(b *browser, method, path string, body any, headers ...string) reply {
	s.t.Helper()
	var rd io.Reader
	slow, isSlow := body.(slowBody)
	if isSlow {
		body = slow.value
	}
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			s.t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	if isSlow {
		rd = &afterwards{Reader: rd, meanwhile: slow.meanwhile}
	}
	r := httptest.NewRequestWithContext(s.t.Context(), method, path, rd)
	r.RemoteAddr = b.address + ":40000"
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		r.Header.Set("Origin", origin)
		r.Header.Set(access.CSRFHeader, "1")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Del(headers[i])
		if headers[i+1] != "" {
			r.Header.Set(headers[i], headers[i+1])
		}
	}
	for name, value := range b.cookies {
		r.AddCookie(cookie(name, value))
	}
	rec := httptest.NewRecorder()
	s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	defer func() {
		if err := res.Body.Close(); err != nil {
			s.t.Error(err)
		}
	}()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		s.t.Fatal(err)
	}
	out := reply{status: res.StatusCode, body: data, header: res.Header, cookies: res.Cookies()}
	for _, c := range out.cookies {
		if c.MaxAge < 0 || c.Value == "" {
			delete(b.cookies, c.Name)
		} else {
			b.cookies[c.Name] = c.Value
		}
	}
	return out
}

// creation reads the options of a registration.
func creation(t testing.TB, r reply) (challenge string, handle []byte) {
	t.Helper()
	var o access.CreationOptions
	if err := json.Unmarshal(r.body, &o); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	h, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		t.Fatal(err)
	}
	return o.Challenge, h
}

func request(t testing.TB, r reply) string {
	t.Helper()
	var o access.RequestOptions
	if err := json.Unmarshal(r.body, &o); err != nil {
		t.Fatalf("%d %s: %v", r.status, r.body, err)
	}
	return o.Challenge
}

// setup registers the first operator's passkey with a fresh host code, in the browser, and returns the passkey.
func (s *server) setup(b *browser, a *webauthntest.Authenticator) *webauthntest.Passkey {
	s.t.Helper()
	code, err := s.svc.IssueSetupCode(s.t.Context())
	if err != nil {
		s.t.Fatal(err)
	}
	return s.register(b, a, code)
}

// register uses a host code to register a passkey.
func (s *server) register(b *browser, a *webauthntest.Authenticator, code string) *webauthntest.Passkey {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": code})
	if start.status != 200 {
		s.t.Fatalf("start the setup: %d %s", start.status, start.body)
	}
	challenge, handle := creation(s.t, start)
	p, reg, err := a.Register(challenge, handle)
	if err != nil {
		s.t.Fatal(err)
	}
	if got := s.do(b, "POST", "/v1/access/setup/finish", map[string]any{"credential": reg}); got.status != 204 {
		s.t.Fatalf("finish the setup: %d %s", got.status, got.body)
	}
	return p
}

// signIn signs in with the passkey and returns the answer of the last step.
func (s *server) signIn(b *browser, a *webauthntest.Authenticator, p *webauthntest.Passkey) reply {
	s.t.Helper()
	start := s.do(b, "POST", "/v1/access/sign-in/start", map[string]any{})
	if start.status != 200 {
		s.t.Fatalf("start the sign-in: %d %s", start.status, start.body)
	}
	as, err := a.Assert(request(s.t, start), p)
	if err != nil {
		s.t.Fatal(err)
	}
	return s.do(b, "POST", "/v1/access/sign-in/finish", map[string]any{"credential": as})
}

// me asks who the browser is: the status, and the operator when it is 200.
func (s *server) me(b *browser) (int, access.Me) {
	s.t.Helper()
	got := s.do(b, "GET", "/v1/access/me", nil)
	var m access.Me
	if got.status == 200 {
		if err := json.Unmarshal(got.body, &m); err != nil {
			s.t.Fatal(err)
		}
	}
	return got.status, m
}

// trail is the installation's trail: kinds, actors and facts.
func (w *world) trail() []directory.TrailEntry {
	w.t.Helper()
	var all []directory.TrailEntry
	after := uuid.Nil
	for {
		page, err := w.door.Trail(w.t.Context(), after, 100)
		if err != nil {
			w.t.Fatal(err)
		}
		all = append(all, page...)
		if len(page) < 100 {
			return all
		}
		after = page[len(page)-1].ID
	}
}

// kinds counts the entries of the trail by kind.
func (w *world) kinds() map[string]int {
	out := map[string]int{}
	for _, e := range w.trail() {
		out[e.Kind]++
	}
	return out
}

// expectKinds checks the trail holds the entries of each kind given, that many times.
func (w *world) expectKinds(want map[string]int) {
	w.t.Helper()
	got := w.kinds()
	for kind, n := range want {
		if got[kind] != n {
			w.t.Errorf("the trail has %d entries of %s, want %d (%v)", got[kind], kind, n, got)
		}
	}
}

// expectInstallation checks the browser reads the installation's state: this cell and that many operators.
func (s *server) expectInstallation(b *browser, operators int64) {
	s.t.Helper()
	got := s.do(b, "GET", "/v1/access/installation", nil)
	var st access.InstallationState
	if err := json.Unmarshal(got.body, &st); got.status != 200 || err != nil || st.Operators != operators || st.Cell != "wall" {
		s.t.Fatalf("the installation: %d %s", got.status, got.body)
	}
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// contains says whether any of the texts holds the secret.
func contains(secret string, texts ...string) bool {
	for _, t := range texts {
		if secret != "" && strings.Contains(t, secret) {
			return true
		}
	}
	return false
}

// whileWaiting runs call in the background and returns its reply once it is held up by a lock (blocked true) or has answered
// without being held up (blocked false): a test then ends the transaction that holds the lock, or knows the lock was not taken.
func (w *world) whileWaiting(call func() reply) (blocked bool, answer func() reply) {
	w.t.Helper()
	watch := testlib.Watch(w.t, w.url)
	got := make(chan reply, 1)
	go func() { got <- call() }()
	// Each look is a round trip to the database; the test's own deadline ends a request that neither answers nor waits.
	for {
		select {
		case r := <-got:
			return false, func() reply { return r }
		default:
		}
		if watch.LockWaiting(w.t.Context()) {
			return true, func() reply { return <-got }
		}
		runtime.Gosched()
	}
}

// unhurried is the server's limiter with no small limits on ceremonies, which the API's own tests cover: these tests sign in
// and try codes far faster than anybody does.
func unhurried(clk clock.Clock) api.RateLimiter {
	b := api.DefaultBuckets()
	b.Start, b.OperatorSignIn = api.Bucket{PerSecond: 1000, Burst: 1000}, api.Bucket{PerSecond: 1000, Burst: 1000}
	b.StartSite, b.StartAll = b.Start, b.Start
	return api.NewTokenBucket(clk, b)
}
