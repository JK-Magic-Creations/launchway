package trail_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/trail"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// now is the time of the server in these tests: the months from February 2027 can be searched, January 2027 is archived.
func now() time.Time { return time.Date(2028, 2, 10, 12, 0, 0, 0, time.UTC) }

func month(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }

// caller is a principal of the tests: who it is, and what the test authorizer grants it where ("" is the installation).
type caller struct {
	kind   entry.ActorKind
	via    string
	grants map[string][]string
}

// callers are the principals of the tests, by the bearer token that names them.
func callers() map[string]caller {
	person := func(grants map[string][]string) caller {
		return caller{kind: entry.ActorPerson, via: entry.ViaSession, grants: grants}
	}
	return map[string]caller{
		"auditor":  person(map[string][]string{"acme": {"audit.read"}}),
		"exporter": person(map[string][]string{"acme": {"audit.read", "audit.export"}}),
		"both":     person(map[string][]string{"acme": {"audit.read"}, "globex": {"audit.read"}}),
		"member":   person(map[string][]string{"acme": {"notes.read"}}),
		// A person an Authorizer wrongly grants the installation's trail: the tenancy part still refuses anyone but an operator.
		"impostor":    person(map[string][]string{"": {"cell.read"}}),
		"operator":    {kind: entry.ActorOperator, via: entry.ViaConsole, grants: map[string][]string{"": {"cell.read"}}},
		"no-cell":     {kind: entry.ActorOperator, via: entry.ViaConsole, grants: map[string][]string{"": {"cell.write"}}},
		"op-in-acme":  {kind: entry.ActorOperator, via: entry.ViaConsole, grants: map[string][]string{"acme": {"audit.read"}}},
		"service-acm": {kind: entry.ActorService, via: entry.ViaToken, grants: map[string][]string{"acme": {"audit.read"}}},
	}
}

// pid is the id of a test principal.
func pid(name string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceURL, []byte("trail-test:"+name)) }

type bearer struct{}

func (bearer) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	name, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	c, known := callers()[name]
	if !ok || !known {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: pid(name), Kind: c.kind, Via: c.via}, nil
}

// grants is the test authorizer: the permission the operation declares, where the caller holds it. It keeps what it was asked.
type grants struct {
	mu    sync.Mutex
	asked []api.AuthzRequest
}

func (g *grants) Authorize(_ context.Context, req api.AuthzRequest) error {
	g.mu.Lock()
	g.asked = append(g.asked, req)
	g.mu.Unlock()
	where := ""
	if !req.Organization.IsZero() {
		where = req.Organization.Slug()
	}
	for name, c := range callers() {
		if pid(name) != req.Principal.ID {
			continue
		}
		for _, p := range c.grants[where] {
			if req.Permission != "" && p == req.Permission {
				return nil
			}
		}
	}
	return api.ErrDenied
}

// world is a server with the trail module, on a cell of two Organizations (acme and globex) whose keys exist.
type world struct {
	t          *testing.T
	cell       *wall.Cell
	url        string
	ts         *httptest.Server
	clk        *clock.Fake
	keys       *crypt.Service
	reg        *entry.Registry
	acme, glob tenancy.Scope
	authz      *grants
	logs       *bytes.Buffer
	logMu      *sync.Mutex
	denials    chan api.DenialRecord
	watch      *records.SearchWatch
}

// watch is the Metrics hook of the tests: it says what became of each denial, so a test waits for the record of a denial
// without sleeping.
type watch struct{ denials chan api.DenialRecord }

func (watch) ObserveRequest(api.RequestObservation) {}

func (watch) ObserveStreamLeak(string) {}

func (m watch) ObserveDenial(what api.DenialRecord) { m.denials <- what }

func newWorld(t *testing.T, tweaks ...func(*trail.Config)) *world {
	t.Helper()
	cell, url := wall.NewCellAt(t)
	w := &world{t: t, cell: cell, url: url, clk: clock.NewFake(now()), keys: crypttest.New(t), reg: entry.NewRegistry(), authz: &grants{}, logs: &bytes.Buffer{}, logMu: &sync.Mutex{}, denials: make(chan api.DenialRecord, 64)}
	w.acme, w.glob = wall.NewOrganization(t, cell, "acme"), wall.NewOrganization(t, cell, "globex")
	crypttest.Provision(t, w.keys, w.acme)
	crypttest.Provision(t, w.keys, w.glob)
	if err := api.DeclareKinds(w.reg); err != nil {
		t.Fatal(err)
	}
	catalog := func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error {
		return wall.InOrg(ctx, w.acme, tenancy.Options{ReadOnly: true}, fn)
	}
	rec, err := records.New(t.Context(), w.reg, catalog, entry.WithClock(w.clk))
	if err != nil {
		t.Fatal(err)
	}
	if w.watch, err = rec.WatchSearches(t.Context()); err != nil {
		t.Fatal(err)
	}
	kinds := tenancy.TrailKinds()
	cfg := trail.Config{Registry: w.reg, Opener: w.keys, Installation: cell, InstallationKinds: kinds, Searches: w.watch.Searches}
	for _, tweak := range tweaks {
		tweak(&cfg)
	}
	mod, err := trail.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: []api.Module{mod}, Organizations: api.CellOrganizations(cell), Platform: api.CellPlatform(cell),
		Authenticator: bearer{}, Authorizer: w.authz, Recorder: rec, Units: wall.Checker(t, cell), Crypt: w.keys, Clock: w.clk, Metrics: watch{w.denials},
		Logger: slog.New(slog.NewJSONHandler(lockedWriter{w.logMu, w.logs}, &slog.HandlerOptions{Level: slog.LevelDebug})), CursorKeys: [][]byte{bytes.Repeat([]byte("c"), 32)},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.ts = httptest.NewServer(srv)
	t.Cleanup(w.ts.Close)
	return w
}

// lockedWriter is a writer of the log that the server's goroutines share.
type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// logged is everything the server logged so far.
func (w *world) logged() string {
	w.logMu.Lock()
	defer w.logMu.Unlock()
	return w.logs.String()
}

// reply is an answer, read.
type reply struct {
	status int
	header http.Header
	body   []byte
}

func (w *world) get(path, who string) reply {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.t.Context(), http.MethodGet, w.ts.URL+path, nil)
	if err != nil {
		w.t.Fatal(err)
	}
	if who != "" {
		req.Header.Set("Authorization", "Bearer "+who)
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
	body, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	return reply{status: res.StatusCode, header: res.Header, body: body}
}

// code is the code of a problem answer.
func (r reply) code(t *testing.T) string {
	t.Helper()
	var p struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatalf("not a problem: %d %q", r.status, r.body)
	}
	return p.Code
}

// page is a page of the trail as a client reads it.
type page struct {
	Items          []trail.Entry `json:"items"`
	NextCursor     *string       `json:"next_cursor"`
	SearchableFrom time.Time     `json:"searchable_from"`
	SettledBefore  time.Time     `json:"settled_before"`
}

// settledNow says whether a page's settled_before is the database's time less the longest transaction and the margin: the
// database runs on this host, so its time is this one's, give or take the test's own run.
func settledNow(p page) bool {
	want := time.Now().Add(-tenancy.SettleAfter)
	return p.SettledBefore.After(want.Add(-time.Minute)) && !p.SettledBefore.After(want)
}

func (r reply) page(t *testing.T) page {
	t.Helper()
	var p page
	if r.status != http.StatusOK {
		t.Fatalf("got %d %s", r.status, r.body)
	}
	if err := json.Unmarshal(r.body, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// all reads every page of a list from path (which carries its query, if any) and returns the ids, in the order read.
func (w *world) all(path, who string) []uuid.UUID {
	w.t.Helper()
	var out []uuid.UUID
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	next := ""
	for range 100 {
		p := w.get(path+next, who).page(w.t)
		for _, e := range p.Items {
			out = append(out, e.ID)
		}
		if p.NextCursor == nil {
			return out
		}
		next = sep + "cursor=" + *p.NextCursor
	}
	w.t.Fatal("the pages do not end")
	return nil
}

// recordedReads are the reads of the Organization's trail its ledger holds, whatever their month, oldest first.
func (w *world) recordedReads(scope tenancy.Scope) []entry.Row {
	w.t.Helper()
	return w.entriesOf(scope, api.KindRead)
}

// entriesOf are the entries of one kind the Organization's ledger holds, oldest first.
func (w *world) entriesOf(scope tenancy.Scope, kind entry.Kind) []entry.Row {
	w.t.Helper()
	var out []entry.Row
	err := wall.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		from, until := records.SearchWindow(time.Now())
		p, err := records.Read(ctx, tx, scope, records.Query{Kind: kind, From: from, Until: until, Limit: records.MaxPageSize})
		for i := len(p.Rows) - 1; i >= 0; i-- {
			out = append(out, p.Rows[i])
		}
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}
