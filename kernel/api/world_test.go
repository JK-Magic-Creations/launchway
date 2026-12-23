package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// bearer is a test authenticator: "Authorization: Bearer <id>" is the principal with that id, when the id is one of the known.
type bearer struct{ known *sync.Map }

func (b bearer) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	id, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if _, known := b.known.Load(id); !ok || !known {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: pid(id), Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
}

// principalNames turns the uuid of a test principal back into its name.
var principalNames sync.Map

// pid is the uuid the test identity part gives the principal of that name: always the same one.
func pid(name string) uuid.UUID {
	id := uuid.NewSHA1(uuid.NameSpaceURL, []byte("test-principal:"+name))
	principalNames.Store(id, name)
	return id
}

// nameOf is the name of a test principal, "" for one no test named.
func nameOf(id uuid.UUID) string {
	name, ok := principalNames.Load(id)
	if !ok {
		return ""
	}
	s, isText := name.(string)
	if !isText {
		return ""
	}
	return s
}

// members is a test authorizer: a principal may use the Organizations listed for it.
type members struct {
	mu    sync.Mutex
	of    map[string][]string
	calls atomic.Int32
}

// revoke takes every Organization away from a principal.
func (m *members) revoke(principal string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.of, principal)
}

func (m *members) Authorize(_ context.Context, req api.AuthzRequest) error {
	m.calls.Add(1)
	m.mu.Lock()
	defer m.mu.Unlock()
	if req.Organization.IsZero() {
		return nil
	}
	for _, slug := range m.of[nameOf(req.Principal.ID)] {
		if slug == req.Organization.Slug() {
			return nil
		}
	}
	return api.ErrDenied
}

func (m *members) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return m.Authorize(ctx, req)
}

// countingOrgs counts the lookups the request path makes.
type countingOrgs struct {
	api.Organizations
	lookups atomic.Int32
}

func (c *countingOrgs) Organization(ctx context.Context, slug string) (tenancy.Organization, error) {
	c.lookups.Add(1)
	return c.Organizations.Organization(ctx, slug)
}

// subscriber records the Organizations whose purge schedule the server started.
type subscriber struct {
	mu   sync.Mutex
	kind []string
	orgs []string
}

func (r *subscriber) Subscribe(_ context.Context, _ tenancy.Tx, scope tenancy.Scope, kind string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.kind = append(r.kind, kind)
	r.orgs = append(r.orgs, scope.Organization().Slug())
	return nil
}

// recorder keeps the audit records.
type recorder struct {
	mu     sync.Mutex
	recs   []api.AuditRecord
	phases chan api.AuditRecord
}

func (r *recorder) Record(_ context.Context, rec api.AuditRecord) error {
	r.mu.Lock()
	r.recs = append(r.recs, rec)
	r.mu.Unlock()
	if rec.Phase != "" {
		r.phases <- rec
	}
	return nil
}

// phase waits for the next record of a stream (open or close) and returns it.
func (r *recorder) phase() api.AuditRecord { return <-r.phases }

func (r *recorder) all() []api.AuditRecord {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]api.AuditRecord(nil), r.recs...)
}

// things is a test module over the contract fragment in contract/testdata: it holds a fixed list in memory and counts what runs.
type things struct {
	created atomic.Int32
	started chan struct{}
	release chan struct{}
	// feed hands the stream handler what to send; sendErr gets what Send answered; watching says a handler has started.
	feed     chan feedItem
	sendErr  chan error
	watching chan struct{}
	// ended says a stream handler has returned.
	ended chan struct{}
	// hold is what a stubborn handler waits on.
	hold chan struct{}
}

// feedItem is one thing for the stream handler to do: send an event, return, or panic.
type feedItem struct {
	Event string
	Data  any
	End   bool
	Panic bool
	// Stubborn makes the handler ignore the end of its stream until the test closes things.hold.
	Stubborn bool
}

type thing struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	State string `json:"state"`
}

type newThing struct {
	Name string `json:"name"`
}

type thingPage struct {
	Items      []thing `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func (*things) Name() string { return "things" }

func (*things) Contract() contract.Fragment {
	data, err := fs.ReadFile(os.DirFS("."), "contract/testdata/things.yaml")
	if err != nil {
		return contract.Fragment{Name: "things"}
	}
	return contract.Fragment{Name: "things", Data: data}
}

func (m *things) Register(r *api.Registry) error {
	if err := api.HandleOrg(r, "listThings", listThings); err != nil {
		return err
	}
	if err := api.HandleOrg(r, "listThingParts", listThings); err != nil {
		return err
	}
	if err := api.HandleOrg(r, "createThing", m.create); err != nil {
		return err
	}
	if err := api.HandleOrg(r, "replaceThing", replaceThing); err != nil {
		return err
	}
	return api.HandleOrgStream(r, "watchThings", m.watch)
}

// watch is the stream handler of the test module: it says hello, then does what the test feeds it until the stream ends.
func (m *things) watch(ctx context.Context, call *api.StreamCall, st *api.Stream) error {
	m.watching <- struct{}{}
	defer func() { m.ended <- struct{}{} }()
	if err := st.Send("hello", map[string]string{"principal": nameOf(call.Principal.ID)}); err != nil {
		return err
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case item := <-m.feed:
			switch {
			case item.Panic:
				panic("the test handler panics")
			case item.End:
				return nil
			case item.Stubborn:
				<-m.hold
				return nil
			}
			err := st.Send(item.Event, item.Data)
			m.sendErr <- err
			if errors.Is(err, api.ErrSlowReader) || errors.Is(err, api.ErrStreamEnded) {
				return err
			}
		}
	}
}

func thingNamed(name string, i int) thing {
	state := "open"
	if i%2 == 1 {
		state = "closed"
	}
	return thing{ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte(name)).String(), Name: name, State: state}
}

func listThings(_ context.Context, call *api.OrgCall, _ api.None) (thingPage, error) {
	page, err := call.Page()
	if err != nil {
		return thingPage{}, err
	}
	switch page.Limit {
	case 3:
		// A handler that checks a cursor of its own and finds it wrong.
		return thingPage{}, fmt.Errorf("a cursor kept in the object: %w", api.ErrCursor)
	case 4:
		// A read that ran past its time.
		return thingPage{}, fmt.Errorf("the list: %w", context.DeadlineExceeded)
	}
	all := []thing{}
	for i, n := range []string{"alpha", "bravo", "charlie", "delta", "echo"} {
		all = append(all, thingNamed(n, i))
	}
	state, _ := call.Query("state")
	key := func(t thing) []string { return []string{t.Name, t.ID} }
	sort.Slice(all, func(i, j int) bool { return strings.Join(key(all[i]), "/") < strings.Join(key(all[j]), "/") })
	if page.Sort == "created" {
		sort.Slice(all, func(i, j int) bool { return all[i].Name > all[j].Name })
		key = func(t thing) []string { return []string{t.Name, t.ID} }
	}
	var rows []thing
	for _, t := range all {
		if (state == "" || t.State == state) && (page.After == nil || after(page, key(t))) {
			rows = append(rows, t)
		}
	}
	rows = rows[:min(len(rows), int(page.Fetch()))]
	items, next, err := api.Paginate(page, rows, key)
	return thingPage{Items: items, NextCursor: next}, err
}

// after says whether a row is after the position of the cursor in the order of the sort.
func after(page api.PageRequest, row []string) bool {
	if page.Sort == "created" {
		return row[0] < page.After[0]
	}
	return row[0] > page.After[0]
}

// thingCreated is the entry a new thing leaves: the things are kept in memory, so the entry is the change the transaction makes.
const thingCreated entry.Kind = "things.created"

// keepInstead says what the retry record keeps in place of the answer: a thing that fits the contract, or a value that does not.
func keepInstead(call *api.OrgCall, name string) error {
	if name == "keepbad" {
		return api.KeepAnswerAs(call.Call, map[string]any{"name": 5})
	}
	return api.KeepAnswerAs(call.Call, thingNamed("kept-instead", 0))
}

func (m *things) create(ctx context.Context, call *api.OrgCall, in newThing) (thing, error) {
	m.created.Add(1)
	switch in.Name {
	case "fail":
		return thing{}, api.NewError("unprocessable", "A rule refuses this name.")
	case "panic":
		panic("boom: SELECT secret FROM users")
	case "driver":
		return thing{}, errors.New(`ERROR: relation "secret_table" does not exist (SQLSTATE 42P01)`)
	case "suspended":
		return thing{}, tenancy.ErrSuspended
	case "slow":
		return thing{}, fmt.Errorf("the change: %w", context.DeadlineExceeded)
	case "hold":
		m.started <- struct{}{}
		<-m.release
	case "keep", "keepbad":
		if err := keepInstead(call, in.Name); err != nil {
			return thing{}, err
		}
	case "crlf":
		call.SetLocation("/x\r\nSet-Cookie: a=b")
		return thingNamed(in.Name, 0), nil
	case "undeclared":
		return thing{}, api.NewError("teapot", "x")
	case "denied":
		return thing{}, fmt.Errorf("the object says no: %w", api.ErrDenied)
	case "revoked":
		return thing{}, fmt.Errorf("the credential was revoked meanwhile: %w", api.ErrUnauthenticated)
	}
	if err := call.Unit.Record(ctx, entry.Entry{Kind: thingCreated, Target: entry.Ref{Kind: "things.thing", ID: uuid.NewSHA1(uuid.NameSpaceURL, []byte(in.Name))}}); err != nil {
		return thing{}, err
	}
	call.SetStatus(http.StatusCreated)
	call.SetLocation("/v1/organizations/" + call.Unit.Slug() + "/things/" + thingNamed(in.Name, 0).ID)
	return thingNamed(in.Name, 0), nil
}

func replaceThing(_ context.Context, call *api.OrgCall, in newThing) (thing, error) {
	etag := api.ETagOf(call.Path("thing"), "v1")
	if err := call.CheckIfMatch(etag); err != nil {
		return thing{}, err
	}
	call.SetETag(etag)
	return thing{ID: call.Path("thing"), Name: in.Name, State: "open"}, nil
}

// world is a server over a real database with two Organizations, and a client for it.
type world struct {
	t       *testing.T
	srv     *api.Server
	ts      *httptest.Server
	things  *things
	orgs    *countingOrgs
	authz   *members
	audit   *recorder
	clk     *clock.Fake
	cell    *admin.Cell
	creds   *sync.Map
	pace    chan struct{}
	grace   chan struct{}
	subs    *subscriber
	metrics *leakCounter
	// rec is the ledger of the world, keys its key service and denialPace the clock of the counts of denials.
	rec        *recordtest.MemoryRecorder
	keys       *crypt.Service
	denialPace *wait.FakePacer
}

// options changes what a world is made of.
type options struct {
	shortTimeout bool
	limiter      api.RateLimiter
	ready        []api.ReadyCheck
	modules      []api.Module
	noAuthn      bool
	noAuthz      bool
	// tweak changes the config before the server is made.
	tweak func(w *world, cfg *api.Config)
	// limiterFor makes the rate limiter once the world's clock exists.
	limiterFor func(w *world) api.RateLimiter
	// markers are texts the test sends that no column of the database may hold in the clear when the test ends.
	markers []string
}

// pause is the wait of the streams' heartbeat in a test: it returns when the test fires it, so no test depends on how long
// anything takes.
func (w *world) pause(ctx context.Context, d time.Duration) error {
	if d == streamGrace {
		select {
		case <-w.grace:
			return nil
		case <-ctx.Done():
			return fmt.Errorf("the test ended the wait: %w", ctx.Err())
		}
	}
	select {
	case <-w.pace:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("the test ended the wait: %w", ctx.Err())
	}
}

// streamGrace is the grace of the streams in a test; a wait of this length is the grace and is ended by firing w.grace.
const streamGrace = 7 * time.Second

// leakCounter is the Metrics of a test world: it counts the leaks of stream handlers.
type leakCounter struct {
	leaks   atomic.Int64
	leaked  chan struct{}
	denials chan api.DenialRecord
}

func (*leakCounter) ObserveRequest(api.RequestObservation) {}

// ObserveDenial hands what became of a denial to a test that waits for it.
func (l *leakCounter) ObserveDenial(what api.DenialRecord) { l.denials <- what }

// denial waits for what became of the next denial.
func (l *leakCounter) denial() api.DenialRecord { return <-l.denials }

func (l *leakCounter) ObserveStreamLeak(string) {
	l.leaks.Add(1)
	l.leaked <- struct{}{}
}

// tick moves the fake clock by d and fires one heartbeat of every stream.
func (w *world) tick(d time.Duration) {
	w.clk.Advance(d)
	w.pace <- struct{}{}
}

func newWorld(t *testing.T, opts options) *world {
	t.Helper()
	cell, appURL := wall.NewCellAt(t, fixture.Source())
	if len(opts.markers) > 0 {
		testlib.Guard(t, appURL, opts.markers...)
	}
	keys := crypttest.New(t)
	for _, slug := range []string{"acme", "globex"} {
		org, err := cell.Create(t.Context(), admin.CreateParams{Slug: slug})
		if err != nil {
			t.Fatal(err)
		}
		crypttest.Provision(t, keys, admin.OrgScope(org))
	}
	rec := recordtest.Memory()
	if err := errors.Join(api.DeclareKinds(rec.Registry()), rec.Registry().Declare("things", entry.Spec{Kind: thingCreated, Explain: "A thing was made."}),
		rec.Registry().Declare("widgets", widgetKinds()...)); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, cell: cell, rec: rec, keys: keys, denialPace: wait.NewFakePacer(), clk: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), audit: &recorder{phases: make(chan api.AuditRecord, 64)}, creds: &sync.Map{}}
	w.pace = make(chan struct{})
	w.grace = make(chan struct{})
	w.subs = &subscriber{}
	w.metrics = &leakCounter{leaked: make(chan struct{}, 8), denials: make(chan api.DenialRecord, 256)}
	w.creds.Store("alice", true)
	w.creds.Store("bob", true)
	w.things = &things{started: make(chan struct{}, 4), release: make(chan struct{}), feed: make(chan feedItem), sendErr: make(chan error, 64), watching: make(chan struct{}, 8), ended: make(chan struct{}, 8), hold: make(chan struct{})}
	w.orgs = &countingOrgs{Organizations: api.CellOrganizations(cell)}
	w.authz = &members{of: map[string][]string{"alice": {"acme"}, "bob": {"acme", "globex"}}}
	cfg := api.Config{
		Modules:       append([]api.Module{relay{}, w.things}, opts.modules...),
		Organizations: w.orgs, Authenticator: bearer{known: w.creds}, Authorizer: w.authz,
		Auditor: w.audit, Limiter: opts.limiter, Ready: opts.ready, Clock: w.clk, Pause: w.pause, Platform: api.CellPlatform(cell), Recorder: rec, Units: wall.Checker(t, cell), Crypt: keys, DenialPacer: w.denialPace, StreamGrace: streamGrace, Jobs: w.subs, Metrics: w.metrics,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
	}
	if opts.shortTimeout {
		core := api.CoreContract()
		core.Data = bytes.ReplaceAll(core.Data, []byte("timeout-ms: 15000"), []byte("timeout-ms: 400"))
		cfg.Core = &core
	}
	if opts.limiterFor != nil {
		cfg.Limiter = opts.limiterFor(w)
	}
	if opts.noAuthn {
		cfg.Authenticator = nil
	}
	if opts.noAuthz {
		cfg.Authorizer = nil
	}
	if opts.tweak != nil {
		opts.tweak(w, &cfg)
	}
	srv, err := api.NewServer(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.srv = srv
	w.ts = httptest.NewServer(srv)
	t.Cleanup(w.ts.Close)
	return w
}

// reply is an answer, read.
type reply struct {
	status int
	header http.Header
	body   []byte
}

func (r reply) problem(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(r.body, &out); err != nil {
		t.Fatalf("not a problem: %q", r.body)
	}
	return out
}

func (r reply) code(t *testing.T) string {
	t.Helper()
	code, ok := r.problem(t)["code"].(string)
	if !ok {
		return ""
	}
	return code
}

// do sends a request as the principal ("" for none) and reads the answer.
func (w *world) do(method, path, who, body string, headers ...string) reply {
	w.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.ts.URL+path, rd)
	if err != nil {
		w.t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := w.ts.Client().Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			w.t.Error(cerr)
		}
	}()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return reply{status: res.StatusCode, header: res.Header, body: data}
}

// orgsOrNil returns Organizations for a config that has Organization routes but never serves one.
func (*world) orgsOrNil() api.Organizations { return stubOrgs{} }

// stubOrgs finds nothing.
type stubOrgs struct{}

func (stubOrgs) Organization(context.Context, string) (tenancy.Organization, error) {
	return tenancy.Organization{}, tenancy.ErrNotFound
}

func (stubOrgs) Scope(tenancy.Organization) tenancy.Scope { return tenancy.Scope{} }

// relay is a test module with the operations of the example module's contract (read from its file, not imported: the kernel
// never imports a module), bound to handlers of its own.
type relay struct{}

func (relay) Name() string { return "relay" }

func (relay) Contract() contract.Fragment {
	data, err := fs.ReadFile(os.DirFS("../.."), "modules/ping/contract.yaml")
	if err != nil {
		return contract.Fragment{Name: "relay"}
	}
	// The Stations' routes of the file name stations.work, which the identity part declares; the server lints a route against the
	// catalogue it serves, so the relay's copy of the file declares it too (the test has no identity part).
	stations := "x-launchway-permissions:\n  stations.work:\n    description: \"Lets a Station claim, renew, finish and hand back its items.\"\n    held: station\n"
	return contract.Fragment{Name: "relay", Data: []byte(strings.Replace(string(data), "x-launchway-permissions:\n", stations, 1))}
}

type pong struct {
	Message string `json:"message"`
}

type who struct {
	Principal    string `json:"principal"`
	Organization struct {
		ID   string `json:"id"`
		Slug string `json:"slug"`
	} `json:"organization"`
}

type echoIn struct {
	Message string `json:"message"`
}

type echoOut struct {
	ID           string `json:"id"`
	Message      string `json:"message"`
	Organization string `json:"organization"`
	Principal    string `json:"principal"`
}

func (relay) Register(r *api.Registry) error {
	if err := api.Handle(r, "ping", func(context.Context, *api.Call, api.None) (pong, error) { return pong{Message: "pong"}, nil }); err != nil {
		return err
	}
	if err := api.HandleOrg(r, "whoami", func(_ context.Context, call *api.OrgCall, _ api.None) (who, error) {
		id, slug := call.Unit.Organization().String(), call.Unit.Slug()
		call.SetETag(api.ETagOf(nameOf(call.Principal.ID), id, slug))
		out := who{Principal: nameOf(call.Principal.ID)}
		out.Organization.ID, out.Organization.Slug = id, slug
		return out, nil
	}); err != nil {
		return err
	}
	if err := api.HandleOrg(r, "echo", func(_ context.Context, call *api.OrgCall, in echoIn) (echoOut, error) {
		return echoOut{ID: uuid.NewString(), Message: in.Message, Organization: call.Unit.Slug(), Principal: nameOf(call.Principal.ID)}, nil
	}); err != nil {
		return err
	}
	if err := api.HandleOrgStream(r, "watch", func(ctx context.Context, _ *api.StreamCall, _ *api.Stream) error {
		<-ctx.Done()
		return nil
	}); err != nil {
		return err
	}
	// The Stations' operations of the file are bound too: the server needs a handler for each operation it serves.
	for _, op := range []string{"pingQueueStationEcho", "pingGetStationEcho", "pingFinishStationEcho", "pingCancelStationEcho"} {
		if err := api.HandleOrg(r, op, func(context.Context, *api.OrgCall, map[string]any) (map[string]any, error) {
			return map[string]any{}, nil
		}); err != nil {
			return err
		}
	}
	return nil
}
