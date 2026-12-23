package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/forwarded"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// alice is the one caller of these tests.
const alice = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"

type bearer struct{}

func (bearer) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	text, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	id, err := uuid.Parse(text)
	if !ok || err != nil {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: id, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
}

type allowAll struct{}

func (allowAll) Authorize(context.Context, api.AuthzRequest) error { return nil }

func (a allowAll) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return a.Authorize(ctx, req)
}

// setup is a migrated test database and the files the server reads its configuration from.
type setup struct {
	url  string
	args []string
	// keyring is the path of the keyring file.
	keyring string
}

// keyRef is the reference of the key-encryption key in the test's keyring file.
const keyRef = "test-kek"

// publicOrigin is the origin the test's browsers reach the installation at.
const publicOrigin = "https://launchway.test"

func newSetup(t *testing.T) setup {
	t.Helper()
	return setupOn(t, testlib.DatabaseURL(t, moduleSources(t)...))
}

// setupOn is newSetup on the database of url, an address as the application login.
func setupOn(t *testing.T, url string) setup {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"db":      url,
		"erase":   testlib.EraseURL(t, url),
		"cursor":  strings.Repeat("k", 32),
		"keyring": `{"keys": {"` + keyRef + `": "` + hex.EncodeToString([]byte(strings.Repeat("r", 32))) + `"}}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return setup{url: url, keyring: filepath.Join(dir, "keyring"), args: []string{
		"-listen", "127.0.0.1:0", "-cell", "main", "-database-url-file", filepath.Join(dir, "db"), "-erase-database-url-file", filepath.Join(dir, "erase"),
		"-erase-login", testlib.EraseLogin, "-cursor-key-file", filepath.Join(dir, "cursor"), "-keyring-file", filepath.Join(dir, "keyring"), "-key-ref", keyRef,
		"-web-dir", testWebDir(t), "-web-headers-file", headersFile(t), "-blob-dir", t.TempDir(), "-public-origin", publicOrigin,
		"-drain", "0s",
	}}
}

// without is the command line with a flag and its value left out.
func (s setup) without(flag string) []string {
	var out []string
	for i := 0; i < len(s.args); i += 2 {
		if s.args[i] != flag {
			out = append(out, s.args[i], s.args[i+1])
		}
	}
	return out
}

// running is a server started by run, on a random port, against a migrated test database.
type running struct {
	t      *testing.T
	base   string
	client *httpclient.Client
	stop   context.CancelFunc
	done   chan int
	setup  setup
}

func start(t *testing.T, w wiring) *running {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	return launch(ctx, t, prepared(t), w, stop)
}

// prepared is a setup with the Organization made, and more flags, which replace those of the setup.
func prepared(t *testing.T, more ...string) setup {
	t.Helper()
	s := newSetup(t)
	s.args = append(s.args, more...)
	makeOrganization(t, s)
	return s
}

// startOn starts the server on a setup made before.
func startOn(t *testing.T, s setup, w wiring) *running {
	t.Helper()
	ctx, stop := context.WithCancel(t.Context())
	return launch(ctx, t, s, w, stop)
}

// launch starts the server of the setup; it stops when ctx ends, which stop does.
func launch(ctx context.Context, t *testing.T, s setup, w wiring, stop context.CancelFunc) *running {
	t.Helper()
	return launchLogging(ctx, t, s, w, stop, io.Discard)
}

// launchLogging is launch with the server's log written to logs.
func launchLogging(ctx context.Context, t *testing.T, s setup, w wiring, stop context.CancelFunc, logs io.Writer) *running {
	t.Helper()
	ready := make(chan string, 1)
	w.ready = ready
	if w.clock == nil {
		w.clock = clock.NewFake(time.Date(2026, 12, 12, 1, 2, 3, 0, time.UTC))
	}
	done := make(chan int, 1)
	go func() { done <- run(ctx, t.Context(), s.args, io.Discard, io.MultiWriter(logs, os.Stderr), w) }()
	select {
	case addr := <-ready:
		client, err := httpclient.New(30*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
		if err != nil {
			t.Fatal(err)
		}
		return &running{t: t, base: "http://" + addr, client: client, stop: stop, done: done, setup: s}
	case code := <-done:
		t.Fatalf("the server stopped with %d before it listened", code)
	}
	return nil
}

// makeOrganization makes the Organization acme in the server's database, with its keys wrapped by the server's keyring.
func makeOrganization(t *testing.T, s setup) {
	t.Helper()
	seedOrganization(t, s, nil)
}

// seedOrganization is makeOrganization on a cell that takes the settings rule says it does (nil: none), which it returns with the
// Organization, for a test that stores more.
func seedOrganization(t *testing.T, s setup, rule admin.SettingRule) (*admin.Cell, tenancy.Organization) {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: s.url, Name: "e2e-setup"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	clk := clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	ring, err := crypt.LoadKeyring(s.keyring)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef(keyRef), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	cell, err := admin.New(admin.Config{Name: "main", Pool: pool, Clock: clk, Participants: participants(keys, &lateBlob{}), Settings: rule})
	if err != nil {
		t.Fatal(err)
	}
	org, err := cell.Create(t.Context(), admin.CreateParams{Slug: "acme"})
	if err != nil {
		t.Fatal(err)
	}
	crypttest.Provision(t, keys, admin.OrgScope(org))
	return cell, org
}

func (r *running) call(method, path, who, body string, headers ...string) (int, string, http.Header) {
	r.t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(r.t.Context(), method, r.base+path, rd)
	if err != nil {
		r.t.Fatal(err)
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
	res, err := r.client.Do(r.t.Context(), req)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			r.t.Error(cerr)
		}
	}()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		r.t.Fatal(err)
	}
	return res.StatusCode, string(text), res.Header
}

func TestTheRealServerServesTheContractTheModulesAndTheDatabaseCheck(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	for _, path := range []string{"/v1/health", "/v1/ready", "/v1/ping", "/v1/openapi.json"} {
		if status, body, _ := r.call("GET", path, "", ""); status != 200 {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	status, body, _ := r.call("GET", "/v1/organizations/acme/whoami", alice, "")
	if status != 200 || !strings.Contains(body, `"slug":"acme"`) {
		t.Errorf("whoami: %d %s", status, body)
	}
	if status, _, _ = r.call("GET", "/v1/organizations/nonesuch/whoami", alice, ""); status != 404 {
		t.Errorf("a missing Organization: %d", status)
	}
	first, one, _ := r.call("POST", "/v1/organizations/acme/echo", alice, `{"message":"hi"}`, "Idempotency-Key", "e2e-key-0001")
	again, two, hdr := r.call("POST", "/v1/organizations/acme/echo", alice, `{"message":"hi"}`, "Idempotency-Key", "e2e-key-0001")
	if first != 200 || again != 200 || one != two || hdr.Get("Idempotency-Replayed") != "true" {
		t.Errorf("echo and its replay: %d %s / %d %s", first, one, again, two)
	}
	// The Git hosting module is served beside ping, on its own tables, migrated with the rest.
	if status, body, _ = r.call("GET", "/v1/organizations/acme/git/repositories", alice, ""); status != 200 || !strings.Contains(body, `"items":[]`) {
		t.Errorf("the repositories of a new Organization: %d %s", status, body)
	}
	// The device management module is served beside them, on its own tables, migrated with the rest.
	if status, body, _ = r.call("GET", "/v1/organizations/acme/devices", alice, ""); status != 200 || !strings.Contains(body, `"items":[]`) {
		t.Errorf("the devices of a new Organization: %d %s", status, body)
	}
	r.stop()
	if code := <-r.done; code != 0 {
		t.Errorf("exit code %d after a shutdown", code)
	}
}

func TestTheRealServerRefusesEveryRequestThatNeedsAnAuthenticatorWhenThereIsNone(t *testing.T) {
	r := start(t, wiring{})
	if status, _, _ := r.call("GET", "/v1/organizations/acme/whoami", alice, ""); status != 401 {
		t.Errorf("a route that needs a caller: %d", status)
	}
	if status, _, _ := r.call("GET", "/v1/ping", "", ""); status != 200 {
		t.Errorf("an open route: %d", status)
	}
	r.stop()
	<-r.done
}

// The server does not start without what it cannot run without, and says which it is: the database, the erase login, the key
// that signs cursors, the key service and the public origin. There is no stand-in for any of them.
func TestTheProgramRefusesAConfigurationThatLacksWhatItNeeds(t *testing.T) {
	s := setup{args: []string{
		"-database-url-file", "d", "-erase-database-url-file", "e", "-erase-login", "l", "-cursor-key-file", "c", "-keyring-file", "k", "-key-ref", "r",
		"-web-dir", "w", "-web-headers-file", "h", "-blob-dir", "b", "-public-origin", publicOrigin,
	}}
	if _, err := configure(s.args); err != nil {
		t.Fatalf("a whole configuration: %v", err)
	}
	cases := map[string]struct {
		args []string
		want error
	}{
		"no database":                       {s.without("-database-url-file"), errNoDatabase},
		"no erase login file":               {s.without("-erase-database-url-file"), errNoErase},
		"no erase login name":               {s.without("-erase-login"), errNoErase},
		"no cursor key":                     {s.without("-cursor-key-file"), errNoCursorKey},
		"no keyring":                        {s.without("-keyring-file"), errNoKeyService},
		"no key reference":                  {s.without("-key-ref"), errNoKeyService},
		"no public origin":                  {s.without("-public-origin"), errNoOrigin},
		"no web directory":                  {s.without("-web-dir"), errNoWeb},
		"no web headers":                    {s.without("-web-headers-file"), errNoWeb},
		"no blob store":                     {s.without("-blob-dir"), errNoStore},
		"two blob stores":                   {append(s.args, "-blob-s3-endpoint", "https://store.test", "-blob-s3-bucket", "b", "-blob-s3-credentials-file", "c"), errTwoStores},
		"a key and a role":                  {append(s.without("-blob-dir"), "-blob-s3-endpoint", "https://store.test", "-blob-s3-bucket", "b", "-blob-s3-credentials-file", "c", "-blob-s3-role"), errNoStore},
		"half an object store":              {append(s.without("-blob-dir"), "-blob-s3-endpoint", "https://store.test", "-blob-s3-bucket", "b"), errNoStore},
		"a bad store network":               {append(s.args, "-blob-s3-allow-networks", "10.0.0.1"), nil},
		"a negative limit of tool calls":    {append(s.args, "-mcp-calls", "-1"), errMCPLimits},
		"a negative limit of Projects":      {append(s.args, "-project-limit", "-1"), errProjectLimits},
		"renewals too rare to keep a lease": {append(s.args, "-station-renew-every", "31s"), errRenewEvery},
		"renewals without a pause":          {append(s.args, "-station-renew-every", "1ms"), errRenewEvery},
		"a depth above its ceiling":         {append(s.args, "-project-depth", "20", "-project-depth-ceiling", "10"), errProjectLimits},
		"an argument":                       {append(s.args, "x"), errUsage},
		"an unknown flag":                   {append(s.args, "-nope"), errUsage},
	}
	for name, c := range cases {
		if _, err := configure(c.args); c.want == nil && err == nil || c.want != nil && !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if code := run(t.Context(), t.Context(), c.args, io.Discard, io.Discard, wiring{}); code != 1 {
			t.Errorf("%s: exit code %d", name, code)
		}
	}
}

// composeWith builds the parts against a test database, with the participants and the clock given.
func composeWith(t *testing.T, clk clock.Clock, participantsOf participantsFunc) error {
	t.Helper()
	_, err := composeParts(t, clk, slog.New(slog.NewTextHandler(io.Discard, nil)), participantsOf)
	return err
}

// composeParts composes the server's parts on a fresh database; the pools are closed when the test ends.
func composeParts(t *testing.T, clk clock.Clock, log *slog.Logger, participantsOf participantsFunc) (*parts, error) {
	t.Helper()
	return composeOn(t, clk, log, participantsOf, modules(nil, "", ""), lives{signal: t.Context(), base: t.Context()})
}

// composePartsOf is composeParts with the modules given.
func composePartsOf(t *testing.T, clk clock.Clock, log *slog.Logger, participantsOf participantsFunc, mods []module.Module) (*parts, error) {
	t.Helper()
	return composeOn(t, clk, log, participantsOf, mods, lives{signal: t.Context(), base: t.Context()})
}

// lives are the two contexts the server composes on: the signal's, which ends first, and the base, which ends after the graph is
// drained.
type lives struct{ signal, base context.Context }

// composeOn is composePartsOf with the contexts it is given: the graph's trail runs on the base, the rest of the parts on the signal's.
func composeOn(t *testing.T, clk clock.Clock, log *slog.Logger, participantsOf participantsFunc, mods []module.Module, c lives) (*parts, error) {
	t.Helper()
	s := newSetup(t)
	a, err := configure(s.args)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := data.Open(t.Context(), data.Config{URL: s.url})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	erase, err := data.OpenErase(t.Context(), data.Config{URL: testlib.EraseURL(t, s.url)}, testlib.EraseLogin)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(erase.Close)
	stores, err := openStores(t.Context(), a.more.store, log, clk)
	if err != nil {
		t.Fatal(err)
	}
	set, err := module.Load(mods...)
	if err != nil {
		t.Fatal(err)
	}
	return compose(c.signal, c.base, log, clk, a, pool, erase, participantsOf, stores, set, wiring{})
}

// levels is a log handler that keeps the level of each line.
type levels struct {
	mu   *sync.Mutex
	seen *[]slog.Level
}

func (levels) Enabled(context.Context, slog.Level) bool { return true }

func (l levels) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	*l.seen = append(*l.seen, r.Level)
	return nil
}

func (l levels) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l levels) WithGroup(string) slog.Handler      { return l }

// The daily check of the ledger's months says nothing while enough are left, warns when few are, and reports an error when fewer
// are left than a server may start with; the server keeps serving in each case.
func TestTheDailyCheckOfTheLedgersMonthsWarnsAndThenReports(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	var mu sync.Mutex
	var seen []slog.Level
	p, err := composeParts(t, clk, slog.New(levels{mu: &mu, seen: &seen}), participants)
	if err != nil {
		t.Fatal(err)
	}
	end := p.rec.Horizon().End
	for _, c := range []struct {
		name string
		at   time.Time
		want []slog.Level
	}{
		{"enough months", clk.Now(), nil},
		{"few months", end.AddDate(0, -4, 0), []slog.Level{slog.LevelWarn}},
		{"too few months", end.AddDate(0, -1, 0), []slog.Level{slog.LevelError}},
	} {
		mu.Lock()
		seen = nil
		mu.Unlock()
		clk.Set(c.at)
		checkHorizon(t.Context(), slog.New(levels{mu: &mu, seen: &seen}), p.rec)
		mu.Lock()
		if !slices.Equal(seen, c.want) {
			t.Errorf("%s: logged %v, want %v", c.name, seen, c.want)
		}
		mu.Unlock()
	}
}

// The key service is the first part to take part in the deletion of an Organization, and the server is not built without it.
func TestTheServerIsNotBuiltWithoutTheKeyServiceFirstInTheDeletion(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	if err := composeWith(t, clk, participants); err != nil {
		t.Fatalf("the server's own participants: %v", err)
	}
	none := func(*crypt.Service, tenancy.Participant) []tenancy.Participant { return nil }
	if err := composeWith(t, clk, none); !errors.Is(err, errNoKeyParticipant) {
		t.Errorf("no participant: %v", err)
	}
	other := func(_ *crypt.Service, store tenancy.Participant) []tenancy.Participant {
		return []tenancy.Participant{otherPart{}, store}
	}
	if err := composeWith(t, clk, other); !errors.Is(err, errNoKeyParticipant) {
		t.Errorf("another participant first: %v", err)
	}
	late := func(keys *crypt.Service, store tenancy.Participant) []tenancy.Participant {
		return []tenancy.Participant{otherPart{}, keys.Participant(), store}
	}
	if err := composeWith(t, clk, late); !errors.Is(err, errNoKeyParticipant) && !errors.Is(err, admin.ErrBadParticipant) {
		t.Errorf("the key service after another: %v", err)
	}
}

// The ledger must have three months of partitions left ahead when the server starts, or every change would soon fail.
func TestTheServerIsNotBuiltWhenTheLedgerHasTooFewMonthsAhead(t *testing.T) {
	late := clock.NewFake(time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC))
	if err := composeWith(t, late, participants); !errors.Is(err, records.ErrHorizon) {
		t.Errorf("a ledger with no months ahead: %v", err)
	}
}

// otherPart is a participant that keeps nothing.
type otherPart struct{}

func (otherPart) Name() string                                          { return "other" }
func (otherPart) Refuse(context.Context, tenancy.Scope) error           { return nil }
func (otherPart) Erase(context.Context, *tenancy.Erasure) (bool, error) { return true, nil }
func (otherPart) Finished(context.Context, uuid.UUID) error             { return nil }

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestTheContractCommandReportsAWriteFailure(t *testing.T) {
	if code := run(t.Context(), t.Context(), []string{"contract"}, failingWriter{}, io.Discard, wiring{}); code != 1 {
		t.Errorf("exit code %d", code)
	}
}

func TestTheRealServerEndsAnOpenStreamWithAReconnectWhenItIsToldToStop(t *testing.T) {
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}})
	req, err := http.NewRequestWithContext(t.Context(), "GET", r.base+"/v1/organizations/acme/watch?count=1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+alice)
	res, err := r.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Log(cerr)
		}
	}()
	rd := bufio.NewReader(res.Body)
	for seen := 0; seen < 2; {
		line, rerr := rd.ReadString('\n')
		if rerr != nil {
			t.Fatalf("the stream ended early: %v", rerr)
		}
		if strings.HasPrefix(line, "data: ") {
			seen++
		}
	}
	r.stop()
	rest, err := io.ReadAll(rd)
	if err != nil {
		t.Fatalf("reading the end of the stream: %v", err)
	}
	if !strings.Contains(string(rest), "event: reconnect") {
		t.Errorf("the end of the stream: %q", rest)
	}
	if code := <-r.done; code != 0 {
		t.Errorf("exit code %d", code)
	}
}

func TestTheTrustedProxiesAreReadAsNetworksAndABadOneIsRefused(t *testing.T) {
	got, err := parseProxies(" 10.0.0.0/8, 2001:db8::/32 ,")
	if err != nil || len(got) != 2 || got[0].String() != "10.0.0.0/8" || got[1].String() != "2001:db8::/32" {
		t.Errorf("two networks: %v %v", got, err)
	}
	if got, err = parseProxies(""); err != nil || len(got) != 0 {
		t.Errorf("none: %v %v", got, err)
	}
	if _, err = parseProxies("10.0.0.1"); err == nil {
		t.Error("an address with no prefix length was accepted")
	}
	for _, wide := range []string{"0.0.0.0/0", "::/0", "0.0.0.0/7", "128.0.0.0/1", "2000::/15", "10.0.0.0/8,0.0.0.0/0", "::ffff:10.0.0.0/104"} {
		if got, err = parseProxies(wide); err == nil {
			t.Errorf("%s was accepted as a list of proxies: %v", wide, got)
		}
	}
	if got, err = parseProxies("10.0.0.0/8,fd00::/16,192.0.2.7/32"); err != nil || len(got) != 3 {
		t.Errorf("the widest networks allowed: %v %v", got, err)
	}
	if got, err = parseProxies("10.1.2.3/8"); !errors.Is(err, forwarded.ErrHostBits) {
		t.Errorf("a network written with host bits set: %v %v, want ErrHostBits", got, err)
	}
}

// namedPart is a participant that keeps nothing, under a name of the server's participants: a deletion begun with it records
// the names the server has, so the server's sweep may finish it.
type namedPart struct{ name string }

func (p namedPart) Name() string                                        { return p.name }
func (namedPart) Refuse(context.Context, tenancy.Scope) error           { return nil }
func (namedPart) Erase(context.Context, *tenancy.Erasure) (bool, error) { return true, nil }

func TestTheRunningServerSweepsAnOrganizationThatIsBeingDeleted(t *testing.T) {
	rounds := make(chan string, 64)
	r := start(t, wiring{authenticator: bearer{}, authorizer: allowAll{}, sweepEvery: time.Second, round: func(name string) {
		select {
		case rounds <- name:
		default:
		}
	}})
	defer func() {
		r.stop()
		if code := <-r.done; code != 0 {
			t.Errorf("the server stopped with %d", code)
		}
	}()
	pool, err := data.Open(t.Context(), data.Config{URL: r.setup.url, Name: "sweep-test"})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	clk := clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC))
	ring, err := crypt.LoadKeyring(r.setup.keyring)
	if err != nil {
		t.Fatal(err)
	}
	keys, err := crypt.New(crypt.Config{Provider: ring, Store: keystore.New(), Refs: crypt.FixedRef(keyRef), Clock: clk})
	if err != nil {
		t.Fatal(err)
	}
	cell, err := admin.New(admin.Config{Name: "main", Pool: pool, Clock: clk, Participants: []tenancy.Participant{keys.Participant(), namedPart{name: blob.ParticipantName}}})
	if err != nil {
		t.Fatal(err)
	}
	org, err := cell.GetBySlug(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = cell.BeginDeletion(t.Context(), org.ID()); err != nil {
		t.Fatal(err)
	}
	// Each look at the schedules is a chance for the sweep, which runs at most once a second; the server is given thirty of
	// them, counted by its own looks and not by a clock of the test.
	for looked := 0; looked < 30; {
		select {
		case name := <-rounds:
			if name != "schedules" {
				continue
			}
			looked++
			got, err := cell.GetByID(t.Context(), org.ID())
			if err != nil {
				t.Fatal(err)
			}
			if got.State() == tenancy.Deleted {
				return
			}
		case <-t.Context().Done():
			t.Fatal("the test ended before the sweep")
		}
	}
	t.Fatal("the server never swept the Organization that is being deleted")
}

// A reading of the indexes of the trails that finds a required index lost is an error at each reading, so that an alert on errors
// fires for as long as it lasts; a note says once when all are valid again. A search index not yet built by the step after
// rollout is a warning when the reading changes, a failed reading of the catalogue is a warning (with an error for a lost index
// it still holds), and a reading with all valid that changed nothing says nothing.
func TestAReadingOfTheTrailsIndexesIsLoggedAsAnErrorWhileARequiredIndexIsLost(t *testing.T) {
	all := records.AllSearches()
	lost := records.SearchesOf(records.TimeIndex, records.KindIndex, records.RequestIndex, records.InstallationKindIndex)
	notBuilt := records.SearchesOf(records.RequiredIndexes()...)
	for _, c := range []struct {
		name          string
		before, after records.Searches
		err           error
		want          []slog.Level
	}{
		{"nothing changed", all, all, nil, nil},
		{"an index lost", all, lost, nil, []slog.Level{slog.LevelError}},
		{"an index still lost", lost, lost, nil, []slog.Level{slog.LevelError}},
		{"all valid again", lost, all, nil, []slog.Level{slog.LevelInfo}},
		{"a search index not built", all, notBuilt, nil, []slog.Level{slog.LevelWarn}},
		{"a search index still not built", notBuilt, notBuilt, nil, nil},
		{"the catalogue not read", all, all, errors.New("down"), []slog.Level{slog.LevelWarn}},
		{"the catalogue not read, an index lost", lost, lost, errors.New("down"), []slog.Level{slog.LevelWarn, slog.LevelError}},
	} {
		var mu sync.Mutex
		var seen []slog.Level
		searchesSeen(t.Context(), slog.New(levels{mu: &mu, seen: &seen}), c.before, c.after, c.err)
		if !slices.Equal(seen, c.want) {
			t.Errorf("%s: logged %v, want %v", c.name, seen, c.want)
		}
	}
}

type baseMark struct{}

// The records of the graph's refusals run on the base context, which ends after the graph is drained at shutdown, and not on the
// signal's context, which ends first: a refusal made during the grace is then really written.
func TestTheGraphRecordsItsRefusalsOnTheBaseContextAndNotTheSignals(t *testing.T) {
	signal, stop := context.WithCancel(t.Context())
	base := context.WithValue(t.Context(), baseMark{}, true)
	p, err := composeOn(t, clock.NewFake(time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)), slog.New(slog.NewTextHandler(io.Discard, nil)), participants, modules(nil, "", ""), lives{signal: signal, base: base})
	if err != nil {
		t.Fatal(err)
	}
	stop()
	trail := p.graph.TrailContext()
	if trail == nil || trail.Value(baseMark{}) == nil || trail.Err() != nil {
		t.Fatalf("the graph's trail runs on %v, after the signal ended", trail)
	}
}

// The real set of modules loads: each kind of resource a module declares has its kind of node in the graph the set builds, and the
// Projects part accepts the kinds.
func TestTheRealModuleSetLoadsAndEveryResourceKindHasItsNodeKind(t *testing.T) {
	set, err := module.Load(modules(nil, "", "")...)
	if err != nil {
		t.Fatal(err)
	}
	g, err := set.NewGraph(graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for owner, kinds := range set.ResourceKinds() {
		for _, k := range kinds {
			seen++
			if _, ok := g.NodeKind(projects.FullKind(owner, k.Name)); !ok {
				t.Errorf("module %s declares the resource kind %s with no node kind of the same name", owner, k.Name)
			}
		}
	}
	if seen < 2 {
		t.Fatalf("only %d resource kinds in the real set: inventory and vault declare one each", seen)
	}
}
