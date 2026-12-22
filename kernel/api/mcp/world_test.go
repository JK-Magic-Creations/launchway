package mcp_test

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
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/mcp"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

const origin = "https://launchway.example"

// who is a test caller: what it may do, and what kind of caller it is.
type who struct {
	kind  entry.ActorKind
	perms []string
}

func id(name string) uuid.UUID { return uuid.NewSHA1(uuid.NameSpaceURL, []byte("mcp-test:"+name)) }

// roster is the authenticator and the Authorizer of the tests: "Bearer <name>" is the caller of that name while the name is a token
// that was not revoked, and what a caller may do is the list of permissions it was given, in the Organizations it was given.
type roster struct {
	mu      sync.Mutex
	callers map[string]who
	orgs    map[string][]string
	live    map[string]bool
	// asked counts the questions the Authorizer was asked about an Organization.
	asked atomic.Int64
	// perOperation makes the roster an Authorizer that decides for each operation, and refuses the operations named in refused.
	perOperation bool
	refused      map[string]bool
}

// DecidesPerOperation says whether the roster reads the operation's id: only when a test made it.
func (r *roster) DecidesPerOperation() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.perOperation
}

func (r *roster) Authenticate(_ context.Context, req *http.Request) (api.Principal, error) {
	name, ok := strings.CutPrefix(req.Header.Get("Authorization"), "Bearer ")
	r.mu.Lock()
	defer r.mu.Unlock()
	c, known := r.callers[name]
	if !ok || !known || !r.live[name] {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: id(name), Kind: c.kind, Via: entry.ViaToken, TokenRef: id("token:" + name)}, nil
}

func (r *roster) Authorize(_ context.Context, req api.AuthzRequest) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if req.Organization.IsZero() {
		return nil
	}
	r.asked.Add(1)
	if r.refused[req.OperationID] {
		return api.ErrDenied
	}
	for name, c := range r.callers {
		if id(name) != req.Principal.ID {
			continue
		}
		for _, slug := range r.orgs[name] {
			if slug != req.Organization.Slug() {
				continue
			}
			for _, p := range c.perms {
				if p == req.Permission {
					return nil
				}
			}
		}
	}
	return api.ErrDenied
}

func (r *roster) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return r.Authorize(ctx, req)
}

// grant gives a caller a permission, and revoke takes its token away.
func (r *roster) allow(name string, perms ...string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c := r.callers[name]
	c.perms = perms
	r.callers[name] = c
}

func (r *roster) revoke(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.live[name] = false
}

type world struct {
	t     *testing.T
	ts    *httptest.Server
	clk   *clock.Fake
	box   *toolbox
	roles *roster
	rec   *recordtest.MemoryRecorder
}

func newWorld(t *testing.T, opts mcp.Options) *world {
	t.Helper()
	w, err := startWorld(t, opts, "")
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// startWorld is newWorld with the toolbox's contract changed to text when it is not empty, and says why the server did not start.
func startWorld(t *testing.T, opts mcp.Options, text string) (*world, error) {
	t.Helper()
	cell, _ := wall.NewCellAt(t, fixture.Source())
	keys := crypttest.New(t)
	for _, slug := range []string{"acme", "globex"} {
		crypttest.Provision(t, keys, wall.NewOrganization(t, cell, slug))
	}
	rec := recordtest.Memory()
	if err := api.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	all := []string{"mcp.use", "toolbox.read", "toolbox.write", "toolbox.admin"}
	roles := &roster{
		callers: map[string]who{
			"alice": {entry.ActorPerson, all}, "vera": {entry.ActorPerson, []string{"mcp.use", "toolbox.read"}},
			"nomcp": {entry.ActorPerson, all[1:]}, "agent-ann": {entry.ActorAgent, all}, "service-sam": {entry.ActorService, all},
			"bob": {entry.ActorPerson, all},
		},
		orgs: map[string][]string{"alice": {"acme"}, "vera": {"acme"}, "nomcp": {"acme"}, "agent-ann": {"acme"}, "service-sam": {"acme"}, "bob": {"acme", "globex"}},
		live: map[string]bool{"alice": true, "vera": true, "nomcp": true, "agent-ann": true, "service-sam": true, "bob": true},
	}
	w := &world{t: t, clk: clock.NewFake(time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)), box: newToolbox(), roles: roles, rec: rec}
	w.box.text = text
	opts.Clock = w.clk
	opts.Origins = []string{origin}
	srv, err := api.NewServer(t.Context(), api.Config{
		Modules: []api.Module{w.box}, Organizations: api.CellOrganizations(cell), Authenticator: roles, Authorizer: api.RefuseAgentDecisions(roles),
		Clock: w.clk, Platform: api.CellPlatform(cell), Recorder: rec, Units: wall.Checker(t, cell), Crypt: keys, MCP: mcp.New(opts),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
	})
	if err != nil {
		return nil, err
	}
	w.ts = httptest.NewServer(srv)
	t.Cleanup(w.ts.Close)
	return w, nil
}

// reply is an answer, read.
type reply struct {
	status int
	header http.Header
	body   []byte
}

// json reads the body as a JSON-RPC answer.
func (r reply) rpc(t *testing.T) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(r.body, &out); err != nil {
		t.Fatalf("not JSON (status %d): %q", r.status, r.body)
	}
	return out
}

// send posts a body to the endpoint of an Organization as a caller ("" for none).
func (w *world) send(org, caller, body string, headers ...string) reply {
	w.t.Helper()
	req, err := http.NewRequestWithContext(w.t.Context(), http.MethodPost, w.ts.URL+"/v1/organizations/"+org+"/mcp", strings.NewReader(body))
	if err != nil {
		w.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if caller != "" {
		req.Header.Set("Authorization", "Bearer "+caller)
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

// call is a JSON-RPC request of the stateless protocol version with its _meta, or of an older version with a header.
func (w *world) call(caller, version, method, params string, headers ...string) reply {
	w.t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":` + params + `}`
	return w.send("acme", caller, body, append([]string{"MCP-Protocol-Version", version}, headers...)...)
}

// meta makes the params of a request of the stateless version.
func meta(rest string) string {
	m := `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{},"io.modelcontextprotocol/clientInfo":{"name":"test-client","version":"1"}}`
	if rest == "" {
		return "{" + m + "}"
	}
	return "{" + rest + "," + m + "}"
}

const (
	v2026 = "2026-07-28"
	v2025 = "2025-11-25"
	v0618 = "2025-06-18"
	v0326 = "2025-03-26"
)

// names lists the tool names of a tools/list answer.
func names(t *testing.T, r reply) []string {
	t.Helper()
	res := obj(r.rpc(t)["result"])
	list := arr(res["tools"])
	out := make([]string, 0, len(list))
	for _, x := range list {
		tool := obj(x)
		name := str(tool["name"])
		out = append(out, name)
	}
	return out
}

// result is the result of an answer.
func result(t *testing.T, r reply) map[string]any {
	t.Helper()
	res, ok := r.rpc(t)["result"].(map[string]any)
	if !ok {
		t.Fatalf("no result in %s", r.body)
	}
	return res
}

// obj, arr, str and num read what a JSON answer holds, and are empty where it holds another thing, so a test compares and does not assert.
func obj(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

func arr(v any) []any {
	a, ok := v.([]any)
	if !ok {
		return nil
	}
	return a
}

func str(v any) string {
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

func num(v any) float64 {
	n, ok := v.(float64)
	if !ok {
		return 0
	}
	return n
}

// is reports that v is the boolean want, and not that it is absent or another thing.
func is(v any, want bool) bool {
	b, ok := v.(bool)
	return ok && b == want
}
