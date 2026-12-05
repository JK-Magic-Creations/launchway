package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The wall, stage S4 and S8: configuration, variables and secret references of one Organization are not reachable from
// another, through every route and tool that reads them, and a request is routed to its Organization from its host
// name before anything else is read. Two Organizations hold the same names with different canaries; a third, with
// nothing in it, is the control.

type wallEnv struct {
	api   *Server
	eng   *engine.Engine
	srv   *httptest.Server
	scope map[string]store.Scope // acme, bravo, empty
	token map[string]string
}

const wallDomain = "example.test"

func newWallEnv(t *testing.T) *wallEnv {
	t.Helper()
	ctx := context.Background()
	eng, err := engine.Open(engine.Options{Database: testdb.NewWalled(t), Logger: quiet(), MultiBase: true, WallWithoutPolicies: !testdb.WallPolicies()})
	if err != nil {
		t.Fatal(err)
	}
	e := &wallEnv{eng: eng, scope: map[string]store.Scope{}, token: map[string]string{}}
	now := time.Now().UnixMilli()
	for _, h := range []string{"acme", "bravo", "empty"} {
		b, err := eng.Bases().CreateBase(ctx, store.NewBase{Handle: h, Now: 1})
		if err != nil {
			t.Fatal(err)
		}
		sc, err := eng.Bases().ServiceScope(ctx, b.ID)
		if err != nil {
			t.Fatal(err)
		}
		e.scope[h] = sc
		if err := eng.Identity().SignIn(sc, "ada", []string{"admins"}, store.Profile{}, "sess-"+h, now, now+3600_000, 0); err != nil {
			t.Fatal(err)
		}
		tok := "lw_" + h + strings.Repeat("0", 30)
		if err := eng.Identity().CreateToken(sc, store.APIToken{ID: "tok_" + h, Name: "ada", User: "ada", CreatedAt: now, ExpiresAt: now + 86400_000}, auth.Hash(tok)); err != nil {
			t.Fatal(err)
		}
		e.token[h] = tok
	}
	router, err := store.NewRouter(eng.Bases(), "*."+wallDomain, false)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Engine: eng, Log: quiet(), RunnerToken: "r", MCP: &MCPOptions{}, Router: router}
	s.Settings = testSettings(t, eng)
	s.Variables = s.Settings.Variables()
	pol, err := auth.NewPolicy([]auth.Binding{{Group: "admins", Role: auth.Admin}})
	if err != nil {
		t.Fatal(err)
	}
	s.Auth = &Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}
	s.BasePolicy = func(store.Scope) *auth.Policy { return pol } // the test gives every Organization the same bindings
	e.api = s
	e.srv = httptest.NewServer(s.Handler())
	t.Cleanup(func() { e.srv.Close(); eng.Close() })
	return e
}

// do sends a request to the Organization whose address is host, with the token of base ("" for none).
func (e *wallEnv) do(t *testing.T, host, base, method, path, body string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = host
	if base != "" {
		req.Header.Set("Authorization", "Bearer "+e.token[base])
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

// as is do for the person of one Organization at its own address.
func (e *wallEnv) as(t *testing.T, base, method, path, body string) (int, string) {
	return e.do(t, base+"."+wallDomain, base, method, path, body)
}

func (e *wallEnv) mustAs(t *testing.T, base, method, path, body string) string {
	t.Helper()
	code, out := e.as(t, base, method, path, body)
	if code/100 != 2 {
		t.Fatalf("%s %s as %s: %d %s", method, path, base, code, out)
	}
	return out
}

func secretRef(key string) string {
	return `{"store":"vault","key":"` + key + `","field":"token"}`
}

// fillSettings gives an Organization the same names as the others, with its own canary in every text.
func (e *wallEnv) fillSettings(t *testing.T, base, canary string) {
	t.Helper()
	// The same variable names in both; a secret reference, a plain value and a locked one.
	e.mustAs(t, base, "PUT", "/api/v1/variables/db_pass", `{"level":"installation","type":"secret","value":`+secretRef("apps/"+canary)+`,"description":"password of `+canary+`"}`)
	e.mustAs(t, base, "PUT", "/api/v1/variables/region", `{"level":"installation","type":"string","value":"`+canary+`-region"}`)
	e.mustAs(t, base, "PUT", "/api/v1/variables/region/lock", `{"level":"installation","reason":"locked by `+canary+`"}`)
	// The same configuration object name in both.
	e.mustAs(t, base, "PUT", "/api/v1/config/unit/pay", `{"spec":{"display_name":"Pay `+canary+`"},"comment":"made by `+canary+`"}`)
}

func canaryIn(s string, canaries ...string) []string {
	var out []string
	for _, c := range canaries {
		if strings.Contains(s, c) {
			out = append(out, c)
		}
	}
	return out
}

func TestSettingsAndVariablesOfOneOrganizationAreNotReachableFromAnother(t *testing.T) {
	e := newWallEnv(t)
	e.fillSettings(t, "acme", "CANARYAAA")
	e.fillSettings(t, "bravo", "CANARYBBB")
	// Only in acme: a name bravo asks for and must find exactly as it finds a name that exists nowhere.
	e.mustAs(t, "acme", "PUT", "/api/v1/config/unit/secret-unit", `{"spec":{"display_name":"only in CANARYAAA"}}`)
	e.mustAs(t, "acme", "PUT", "/api/v1/variables/only_acme", `{"level":"installation","type":"string","value":"CANARYAAA-only"}`)

	reads := []string{
		"/api/v1/variables?level=installation",
		"/api/v1/variables?level=organization",
		"/api/v1/config",
		"/api/v1/config/unit",
		"/api/v1/config/unit/pay",
		"/api/v1/config/history",
		"/api/v1/config/unit/pay/history",
		"/api/v1/config/imports",
		"/api/v1/config/export",
	}
	for _, who := range []struct{ base, other, mine string }{{"acme", "CANARYBBB", "CANARYAAA"}, {"bravo", "CANARYAAA", "CANARYBBB"}, {"empty", "CANARYAAA", "CANARYBBB"}} {
		for _, p := range reads {
			code, body := e.as(t, who.base, "GET", p, "")
			if who.base == "empty" && strings.HasPrefix(p, "/api/v1/config/unit/pay") && code == 404 {
				continue // the control has no such object
			}
			if code != 200 {
				t.Errorf("%s reading %s: %d %s", who.base, p, code, body)
				continue
			}
			if got := canaryIn(body, "CANARYAAA", "CANARYBBB"); who.base == "empty" && len(got) > 0 || who.base != "empty" && hasString(got, who.other) {
				t.Errorf("%s reading %s sees %v: %s", who.base, p, got, body)
			}
		}
	}
	// The control sees nothing at all, and what each sees of its own is its own.
	if _, body := e.as(t, "empty", "GET", "/api/v1/variables?level=installation", ""); strings.Contains(body, "db_pass") || strings.Contains(body, "region") {
		t.Errorf("the empty Organization sees variables: %s", body)
	}
	if _, body := e.as(t, "acme", "GET", "/api/v1/variables?level=installation", ""); !strings.Contains(body, "apps/CANARYAAA") || !strings.Contains(body, "only_acme") {
		t.Errorf("acme does not see its own: %s", body)
	}
	if _, body := e.as(t, "bravo", "GET", "/api/v1/variables?level=installation", ""); !strings.Contains(body, "apps/CANARYBBB") || strings.Contains(body, "only_acme") {
		t.Errorf("bravo sees: %s", body)
	}
	// A lock in one is no lock in the other: bravo's own value changes in acme's locked name only where bravo locked it.
	if code, _ := e.as(t, "bravo", "PUT", "/api/v1/variables/region", `{"level":"installation","type":"string","value":"changed"}`); code != 200 {
		t.Errorf("a change of bravo's own variable: %d", code)
	}
	if _, body := e.as(t, "acme", "GET", "/api/v1/variables?level=installation", ""); strings.Contains(body, `"changed"`) || !strings.Contains(body, "CANARYAAA-region") {
		t.Errorf("acme's variable was affected by bravo's change: %s", body)
	}
	// Bravo's delete of the same name leaves acme's.
	e.mustAs(t, "bravo", "DELETE", "/api/v1/variables/db_pass?level=installation", "")
	if _, body := e.as(t, "acme", "GET", "/api/v1/variables?level=installation", ""); !strings.Contains(body, "apps/CANARYAAA") {
		t.Errorf("acme lost its variable when bravo deleted the same name: %s", body)
	}

	// Uniform not-found: another Organization's object and one that exists nowhere answer in the same words.
	missing := func(base, path string) (int, string) {
		code, body := e.as(t, base, "GET", path, "")
		return code, body
	}
	for _, c := range []struct{ foreign, nowhere string }{
		{"/api/v1/config/unit/secret-unit", "/api/v1/config/unit/no-such-unit"},
		{"/api/v1/config/unit/secret-unit/history", "/api/v1/config/unit/no-such-unit/history"},
		{"/api/v1/variables/only_acme/nothing", "/api/v1/variables/no_such_var/nothing"},
	} {
		fc, fb := missing("bravo", c.foreign)
		nc, nb := missing("bravo", c.nowhere)
		if fc != nc {
			t.Errorf("%s answers %d, a name that exists nowhere answers %d", c.foreign, fc, nc)
		}
		fb = strings.NewReplacer("secret-unit", "NAME", "only_acme", "NAME").Replace(fb)
		nb = strings.NewReplacer("no-such-unit", "NAME", "no_such_var", "NAME").Replace(nb)
		if fb != nb {
			t.Errorf("%s answers %q, a name that exists nowhere answers %q", c.foreign, fb, nb)
		}
	}
	// Deleting, restoring and changing acme's object by name from bravo does not find it.
	for _, m := range [][3]string{{"DELETE", "/api/v1/config/unit/secret-unit", ""}, {"POST", "/api/v1/config/unit/secret-unit/restore", ""}} {
		if code, body := e.as(t, "bravo", m[0], m[1], m[2]); code != 404 || strings.Contains(body, "CANARY") {
			t.Errorf("bravo %s %s: %d %s", m[0], m[1], code, body)
		}
	}
	if code, body := e.as(t, "acme", "GET", "/api/v1/config/unit/secret-unit", ""); code != 200 || !strings.Contains(body, "only in CANARYAAA") {
		t.Errorf("acme's object after bravo's attempts: %d %s", code, body)
	}
	// Creating acme's name in bravo works as it does for a fresh name: nothing says it exists elsewhere.
	if code, body := e.as(t, "bravo", "POST", "/api/v1/config/unit", `{"name":"secret-unit","spec":{"display_name":"bravo's own"}}`); code != 200 && code != 201 {
		t.Errorf("creating a name that exists only in another Organization: %d %s", code, body)
	}
	if _, body := e.as(t, "acme", "GET", "/api/v1/config/unit/secret-unit", ""); strings.Contains(body, "bravo's own") {
		t.Errorf("acme's object was changed from bravo: %s", body)
	}
	// Each Organization's history and revision are its own, and its change ids count from 1.
	for _, base := range []string{"acme", "bravo"} {
		_, body := e.as(t, base, "GET", "/api/v1/config/history", "")
		var h struct {
			Changes []struct {
				ID int64 `json:"id"`
			} `json:"changes"`
		}
		_ = json.Unmarshal([]byte(body), &h)
		for _, c := range h.Changes {
			if c.ID < 1 || c.ID > int64(len(h.Changes)) {
				t.Errorf("%s: a change id %d that counts more than the Organization's own %d changes", base, c.ID, len(h.Changes))
			}
		}
	}
}

func hasString(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Another Organization's token or session is no credential here; the answer is the one for a token that never existed.
func TestACredentialOfOneOrganizationIsNotOneOfAnother(t *testing.T) {
	e := newWallEnv(t)
	e.fillSettings(t, "acme", "CANARYAAA")
	unknown := func(host string) (int, string) {
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/variables?level=installation", nil)
		req.Host = host
		req.Header.Set("Authorization", "Bearer lw_"+strings.Repeat("f", 33))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	wantCode, wantBody := unknown("bravo." + wallDomain)
	if wantCode != 401 {
		t.Fatalf("a token that never existed: %d %s", wantCode, wantBody)
	}
	// acme's token, shown at bravo's address and at the control's.
	for _, host := range []string{"bravo." + wallDomain, "empty." + wallDomain} {
		code, body := e.do(t, host, "acme", "GET", "/api/v1/variables?level=installation", "")
		if code != wantCode || body != wantBody || strings.Contains(body, "CANARY") {
			t.Errorf("acme's token at %s: %d %s (want %d %s)", host, code, body, wantCode, wantBody)
		}
	}
	// And the other way round at acme's own address.
	if code, body := e.do(t, "acme."+wallDomain, "bravo", "GET", "/api/v1/variables?level=installation", ""); code != 401 || strings.Contains(body, "CANARY") {
		t.Errorf("bravo's token at acme's address: %d %s", code, body)
	}
	// A session cookie of acme at bravo's address.
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/variables?level=installation", nil)
	req.Host = "bravo." + wallDomain
	_ = e.eng.Identity().SignIn(e.scope["acme"], "cora", []string{"admins"}, store.Profile{}, auth.Hash("cookie-of-acme"), time.Now().UnixMilli(), time.Now().Add(time.Hour).UnixMilli(), 0)
	req.AddCookie(&http.Cookie{Name: sessionCookie, Value: "cookie-of-acme"})
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Errorf("acme's session at bravo's address: %d", resp.StatusCode)
	}
	req.Host = "acme." + wallDomain
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("acme's session at its own address: %d", resp.StatusCode)
	}
}

// An address that names no active Organization gets one answer, whatever the reason; the path form works the same.
func TestRoutingAnswersOneWayForEveryAddressThatNamesNoOrganization(t *testing.T) {
	e := newWallEnv(t)
	if err := e.eng.Bases().SetStatus(context.Background(), e.scope["empty"].ID(), "suspended"); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		code int
		body string
		hdr  string
	}
	ask := func(host string) answer {
		req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/info", nil)
		req.Host = host
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return answer{resp.StatusCode, string(b), resp.Header.Get("Content-Type")}
	}
	want := ask("never-made." + wallDomain)
	if want.code != 404 {
		t.Fatalf("an unknown Organization: %+v", want)
	}
	for _, h := range []string{
		"empty." + wallDomain,       // suspended
		"admin." + wallDomain,       // reserved
		"www." + wallDomain,         // reserved
		"status." + wallDomain,      // reserved
		"x." + wallDomain,           // too short to be a label
		wallDomain,                  // the bare domain
		"a.b.acme." + wallDomain,    // more than one label
		"acme.other.test",           // another domain
		"ACME.evil." + wallDomain,   // not the Organization's label
		"acme-." + wallDomain,       // malformed
		"acme." + wallDomain + ".x", // a suffix of its own
		"",
	} {
		if got := ask(h); got != want {
			t.Errorf("host %q answers %+v, an unknown Organization answers %+v", h, got, want)
		}
	}
	// A real one answers.
	for _, h := range []string{"acme." + wallDomain, "ACME." + wallDomain, "acme." + wallDomain + ":8443"} {
		if got := ask(h); got.code != 200 {
			t.Errorf("host %q: %+v", h, got)
		}
	}
	// Resumed, the Organization answers again.
	if err := e.eng.Bases().SetStatus(context.Background(), e.scope["empty"].ID(), "active"); err != nil {
		t.Fatal(err)
	}
	if got := ask("empty." + wallDomain); got.code != 200 {
		t.Errorf("a resumed Organization: %+v", got)
	}
}

// Routes that are not yet Organization-scoped do not answer for an Organization other than the server's own: they
// would show the installation's one set of tables.
func TestRoutesNotYetScopedAnswerNotFoundForOtherOrganizations(t *testing.T) {
	e := newWallEnv(t)
	for _, p := range []string{"/api/v1/runs", "/api/v1/projects", "/api/v1/tokens", "/api/v1/audit"} {
		code, body := e.as(t, "acme", "GET", p, "")
		_, other := e.as(t, "bravo", "GET", p, "")
		if code != 404 {
			t.Errorf("%s answered %d for an Organization that is not the server's own: %s", p, code, body)
		}
		if body != other {
			t.Errorf("%s answers differ between Organizations: %q %q", p, body, other)
		}
	}
	if code, _ := e.as(t, "acme", "GET", "/api/v1/info", ""); code != 200 {
		t.Errorf("info: %d", code)
	}
}

// The same story through the MCP tools: they call the routes with the request's Organization.
type hostTransport struct {
	host, token string
}

func (h hostTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Host = h.host
	if h.token != "" {
		r.Header.Set("Authorization", "Bearer "+h.token)
	}
	return http.DefaultTransport.RoundTrip(r)
}

func (e *wallEnv) mcp(t *testing.T, host, base string) *mcp.ClientSession {
	t.Helper()
	token := ""
	if base != "" {
		token = e.token[base]
	}
	client := mcp.NewClient(&mcp.Implementation{Name: "wall-test", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: e.srv.URL + mcpPath,
		HTTPClient: &http.Client{Transport: hostTransport{host, token}}, DisableStandaloneSSE: true}, nil)
	if err != nil {
		t.Fatalf("connecting to %s: %v", host, err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

func TestMCPToolsReadOnlyTheirOwnOrganization(t *testing.T) {
	e := newWallEnv(t)
	e.fillSettings(t, "acme", "CANARYAAA")
	e.fillSettings(t, "bravo", "CANARYBBB")
	for _, who := range []struct{ base, other, mine string }{{"acme", "CANARYBBB", "CANARYAAA"}, {"bravo", "CANARYAAA", "CANARYBBB"}} {
		cs := e.mcp(t, who.base+"."+wallDomain, who.base)
		for tool, args := range map[string]map[string]any{
			"list_variables":          {"level": "installation"},
			"get_effective_config":    nil,
			"get_config_overview":     {},
			"list_config":             {"kind": "unit"},
			"get_config":              {"kind": "unit", "name": "pay"},
			"get_config_history":      {},
			"list_config_imports":     {},
			"get_effective_variables": nil,
		} {
			if args == nil {
				continue // needs a Repository that neither has
			}
			out, errText := call(t, cs, tool, args)
			text := errText
			if errText == "" {
				text = asJSON(out)
			}
			if strings.Contains(text, who.other) {
				t.Errorf("%s as %s shows the other Organization: %s", tool, who.base, text)
			}
		}
		out := mustCall(t, cs, "list_variables", map[string]any{"level": "installation"})
		if !strings.Contains(asJSON(out), "apps/"+who.mine) {
			t.Errorf("%s: list_variables does not show its own: %s", who.base, asJSON(out))
		}
	}
	// A tool of acme's token at bravo's address is refused as any bad token is, and one that reads a route that is not
	// yet Organization-scoped finds nothing.
	req, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "x", "version": "1"}}})
	for _, host := range []string{"bravo." + wallDomain, "empty." + wallDomain} {
		r, _ := http.NewRequest("POST", e.srv.URL+mcpPath, bytes.NewReader(req))
		r.Host = host
		r.Header.Set("Authorization", "Bearer "+e.token["acme"])
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 401 || strings.Contains(string(b), "CANARY") {
			t.Errorf("acme's token at %s over MCP: %d %s", host, resp.StatusCode, b)
		}
	}
	cs := e.mcp(t, "acme."+wallDomain, "acme")
	if _, errText := call(t, cs, "list_runs", map[string]any{}); errText == "" {
		t.Error("a run-engine tool answered for an Organization that is not the server's own")
	}
}

// Fail closed: every route is either Organization-aware or answers the one not-found for an Organization that is not
// the server's own, whatever its method, access class or authentication (webhooks, Git, streams, Stations, public pages).
func TestEveryRouteIsScopedOrAnswersNotFoundForAnotherOrganization(t *testing.T) {
	e := newWallEnv(t)
	vars := regexp.MustCompile(`\{[^}]*\}`)
	checked := 0
	for _, rt := range e.api.routes() {
		if baseAware(rt.pattern) {
			continue
		}
		method, path, _ := strings.Cut(rt.pattern, " ")
		if strings.HasPrefix(path, "/{owner}/") {
			continue // the Git address aliases are not served for another Organization at all: the page that is there shows no data
		}
		path = vars.ReplaceAllString(path, "x")
		for _, base := range []string{"", "acme"} {
			code, body := e.do(t, "acme."+wallDomain, base, method, path, "")
			if code != 404 || (method != "HEAD" && !strings.Contains(body, `"not found"`)) {
				t.Errorf("%s as %q for another Organization: %d %s", rt.pattern, base, code, body)
			}
		}
		checked++
	}
	if checked < 100 {
		t.Errorf("only %d routes were checked", checked)
	}
}

// With no policy for an Organization, nobody has a role there, whatever the installation's bindings say.
func TestAnOrganizationWithoutAPolicyGivesNobodyARole(t *testing.T) {
	e := newWallEnv(t)
	e.api.BasePolicy = nil
	for _, p := range []string{"/api/v1/config", "/api/v1/config/unit", "/api/v1/variables?level=installation"} {
		code, body := e.as(t, "acme", "GET", p, "")
		if code == 200 {
			t.Errorf("%s answered for a person with no role: %s", p, body)
		}
	}
}
