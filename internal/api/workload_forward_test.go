package api

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/deploy/argocd"
	"github.com/jk-magic-creations/launchway/internal/deploy/inspect"
	"github.com/jk-magic-creations/launchway/internal/engine"
)

// dialPods is a cluster whose pods all answer on one local server.
type dialPods struct{ addr string }

func (p dialPods) Exec(context.Context, string, string, string, []string, inspect.StreamIO) error {
	return nil
}
func (p dialPods) Debug(context.Context, inspect.DebugSpec, inspect.StreamIO, func(string)) error {
	return nil
}
func (p dialPods) Forward(ctx context.Context, _, _ string, _ int) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", p.addr)
}

type noRedirect struct{ c *http.Client }

func newNoRedirect() noRedirect {
	return noRedirect{&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (n noRedirect) do(t *testing.T, method, url, body string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	if method != http.MethodGet {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Launchway-CSRF", "1")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Add(hdr[i], hdr[i+1])
	}
	resp, err := n.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

// A pod's port in the browser, through the whole path: a grant lets the person open it, the start
// address works once and gives a cookie for that session's path, the pod's answers are stripped
// of what could act beyond the page, scripts are refused without a separate origin, a large
// POST arrives whole, and ending the person's sign-in ends the port.
func TestForwardProxyEndToEnd(t *testing.T) {
	pod := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Set-Cookie", "pod=1")
		w.Header().Set("Link", "</x.js>; rel=preload")
		w.Header().Set("Clear-Site-Data", `"cookies"`)
		w.Header().Set("X-Accel-Redirect", "/internal/secret")
		w.Header().Set("X-Sendfile", "/etc/passwd")
		switch r.URL.Path {
		case "/app.js":
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = io.WriteString(w, "alert(1)")
		case "/len":
			b, _ := io.ReadAll(r.Body)
			_, _ = io.WriteString(w, "n"+strconv.Itoa(len(b)))
		case "/go":
			w.Header().Set("Location", "/hello")
			w.WriteHeader(http.StatusFound)
		case "/away":
			w.Header().Set("Location", "https://elsewhere.example/x")
			w.WriteHeader(http.StatusFound)
		case "/slash":
			w.Header().Set("Location", "//elsewhere.example/x")
			w.WriteHeader(http.StatusFound)
		case "/rel":
			w.Header().Set("Location", "hello")
			w.WriteHeader(http.StatusFound)
		default:
			w.Header().Set("Content-Type", "text/plain")
			_, _ = io.WriteString(w, "hello from the pod")
		}
	}))
	defer pod.Close()
	ie := setupInspectWith(t, argocd.Inspect{Read: true, Forward: true}, false, dialPods{pod.Listener.Addr().String()})
	tgt, err := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	if err != nil {
		t.Fatal(err)
	}
	pol, err := auth.NewPolicy([]auth.Binding{{User: "ada", Role: auth.Operator}})
	if err != nil {
		t.Fatal(err)
	}
	wp, err := auth.NewWorkloadPolicy([]auth.WorkloadGrant{{User: "ada", Permissions: []string{auth.AccessForward}, Airfields: []string{tgt.Target}}}, auth.WorkloadLimits{})
	if err != nil {
		t.Fatal(err)
	}
	ie.api.Auth = &Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp})
	now := time.Now()
	const cookieValue = "ada-session-value"
	if err := ie.eng2.SignIn("ada", nil, engine.Profile{}, auth.Hash(cookieValue), now.UnixMilli(), now.Add(time.Hour).UnixMilli(), 0); err != nil {
		t.Fatal(err)
	}
	me := sessionCookie + "=" + cookieValue
	c := newNoRedirect()
	open := ie.srv2.URL + "/api/v1/runs/" + ie.runID + "/deployments/" + ie.dep + "/access/sessions"
	resp, body := c.do(t, "POST", open, `{"kind":"forward","pod":"shop-bbb-1","port":8080,"mode":"http"}`, "Cookie", me)
	if resp.StatusCode != 201 {
		t.Fatalf("opening: %d %s", resp.StatusCode, body)
	}
	var out SessionOut
	mustJSON(t, body, &out)
	if !strings.HasPrefix(out.URL, forwardOpenPrefix) || out.Recorded {
		t.Fatalf("%+v", out)
	}
	// Someone else holding the address gets nothing from it: not signed in as ada, not the cookie.
	if resp, _ := c.do(t, "GET", ie.srv2.URL+out.URL, ""); resp.StatusCode != 403 {
		t.Fatalf("the start address worked for a stranger: %d", resp.StatusCode)
	}
	resp, _ = c.do(t, "GET", ie.srv2.URL+out.URL, "", "Cookie", me)
	if resp.StatusCode != 303 {
		t.Fatalf("start: %d", resp.StatusCode)
	}
	var fwd *http.Cookie
	for _, ck := range resp.Cookies() {
		if ck.Name == forwardCookie {
			fwd = ck
		}
	}
	// On Launchway's own origin the sandboxed page's requests are cross-site: Lax, host-only, this session's path.
	if fwd == nil || !fwd.HttpOnly || fwd.SameSite != http.SameSiteLaxMode || fwd.Domain != "" || fwd.Path != forwardPathPrefix+out.ID+"/" {
		t.Fatalf("cookie %+v", fwd)
	}
	if resp, _ = c.do(t, "GET", ie.srv2.URL+out.URL, "", "Cookie", me); resp.StatusCode != 410 {
		t.Fatalf("the start address worked twice: %d", resp.StatusCode)
	}
	base := ie.srv2.URL + forwardPathPrefix + out.ID
	fc := forwardCookie + "=" + fwd.Value
	resp, body = c.do(t, "GET", base+"/hello", "", "Cookie", fc)
	if resp.StatusCode != 200 || body != "hello from the pod" {
		t.Fatalf("hello: %d %q", resp.StatusCode, body)
	}
	for _, h := range []string{"Set-Cookie", "Link", "Clear-Site-Data"} {
		if resp.Header.Get(h) != "" {
			t.Errorf("the pod's %s reached the browser", h)
		}
	}
	if csp := strings.Join(resp.Header.Values("Content-Security-Policy"), "|"); !strings.Contains(csp, "sandbox") || strings.Contains(csp, "allow-scripts") || strings.Contains(csp, "allow-same-origin") {
		t.Errorf("no sandbox: %q", resp.Header.Values("Content-Security-Policy"))
	}
	if resp, _ = c.do(t, "GET", base+"/go", "", "Cookie", fc); resp.Header.Get("Location") != forwardPathPrefix+out.ID+"/hello" {
		t.Errorf("redirect left the address: %q", resp.Header.Get("Location"))
	}
	for path, name := range map[string]string{"/away": "an address elsewhere", "/slash": "a protocol-relative address", "/rel": "a relative address"} {
		if resp, _ = c.do(t, "GET", base+path, "", "Cookie", fc); resp.Header.Get("Location") != "" {
			t.Errorf("%s was passed on: %q", name, resp.Header.Get("Location"))
		}
	}
	for _, h := range []string{"X-Accel-Redirect", "X-Sendfile"} {
		if resp, _ = c.do(t, "GET", base+"/hello", "", "Cookie", fc); resp.Header.Get(h) != "" {
			t.Errorf("the pod's %s reached the browser", h)
		}
	}
	if resp, _ = c.do(t, "GET", base+"/app.js", "", "Cookie", fc, "Sec-Fetch-Mode", "no-cors"); resp.StatusCode != 403 {
		t.Errorf("a script was served on Launchway's own origin: %d", resp.StatusCode)
	}
	if resp, _ = c.do(t, "GET", base+"/app.js", "", "Cookie", fc, "Sec-Fetch-Mode", "navigate"); resp.StatusCode != 200 {
		t.Errorf("a top-level navigation to a script is refused: %d", resp.StatusCode)
	}
	if _, body = c.do(t, "POST", base+"/len", strings.Repeat("z", 200_000), "Cookie", fc); body != "n200000" {
		t.Errorf("a large POST arrived as %q", body)
	}
	if resp, _ = c.do(t, "GET", base+"/hello", ""); resp.StatusCode != 403 {
		t.Errorf("no cookie: %d", resp.StatusCode)
	}
	if resp, _ = c.do(t, "GET", base+"/hello", "", "Cookie", forwardCookie+"=bad.zz.bad"); resp.StatusCode != 403 {
		t.Errorf("a made-up cookie: %d", resp.StatusCode)
	}
	// With a separate origin set, each session has a host of its own and its cookie is Strict and host-only.
	wp2, err := auth.NewWorkloadPolicy([]auth.WorkloadGrant{{User: "ada", Permissions: []string{auth.AccessForward}, Airfields: []string{tgt.Target}}}, auth.WorkloadLimits{ForwardOrigin: "http://pods.test"})
	if err != nil {
		t.Fatal(err)
	}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp2})
	resp, body = c.do(t, "POST", open, `{"kind":"forward","pod":"shop-bbb-1","port":8080,"mode":"http"}`, "Cookie", me)
	var out2 SessionOut
	mustJSON(t, body, &out2)
	host2 := hostLabel(out2.ID) + ".pods.test"
	if resp.StatusCode != 201 || strings.Contains(host2, "_") {
		t.Fatalf("second session: %d %s", resp.StatusCode, body)
	}
	if resp, _ = c.do(t, "GET", ie.srv2.URL+out2.URL, ""); resp.StatusCode != 403 {
		t.Fatalf("the click-through worked for a stranger: %d", resp.StatusCode)
	}
	resp, _ = c.do(t, "GET", ie.srv2.URL+out2.URL, "", "Cookie", me)
	loc := resp.Header.Get("Location")
	if resp.StatusCode != 303 || !strings.HasPrefix(loc, "http://"+host2+forwardStartPrefix) || len(resp.Cookies()) != 0 {
		t.Fatalf("hand-over: %d %q", resp.StatusCode, loc)
	}
	startPath := strings.TrimPrefix(loc, "http://"+host2)
	if resp, _ = c.do(t, "GET", ie.srv2.URL+out2.URL, "", "Cookie", me); resp.StatusCode != 410 {
		t.Errorf("the click-through worked twice: %d", resp.StatusCode)
	}
	// The start address is only good on the session's own host, and once.
	if resp, _ = c.do(t, "GET", ie.srv2.URL+startPath, ""); resp.StatusCode != 404 {
		t.Errorf("the start address worked on another host: %d", resp.StatusCode)
	}
	req0, _ := http.NewRequest("GET", ie.srv2.URL+startPath, nil)
	req0.Host = host2
	r0, err := c.c.Do(req0)
	if err != nil {
		t.Fatal(err)
	}
	r0.Body.Close()
	var fwd2 *http.Cookie
	for _, ck := range r0.Cookies() {
		if ck.Name == forwardCookie {
			fwd2 = ck
		}
	}
	if r0.StatusCode != 303 || fwd2 == nil || fwd2.SameSite != http.SameSiteStrictMode || !fwd2.HttpOnly || fwd2.Domain != "" || fwd2.Path != forwardPathPrefix+out2.ID+"/" {
		t.Fatalf("start on its own host: %d %+v", r0.StatusCode, fwd2)
	}
	get := func(host, path string, hdr ...string) (*http.Response, string) {
		req, _ := http.NewRequest("GET", ie.srv2.URL+path, nil)
		req.Host = host
		req.Header.Set("Cookie", forwardCookie+"="+fwd2.Value)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		r, err := c.c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r, string(b)
	}
	resp, body = get(host2, forwardPathPrefix+out2.ID+"/hello")
	csp := strings.Join(resp.Header.Values("Content-Security-Policy"), "|")
	if resp.StatusCode != 200 || body != "hello from the pod" || !strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("on its own host: %d %q %q", resp.StatusCode, body, csp)
	}
	if resp, _ = get(host2, forwardPathPrefix+out2.ID+"/app.js", "Sec-Fetch-Mode", "no-cors"); resp.StatusCode != 200 {
		t.Errorf("a pod's script is refused on its own host: %d", resp.StatusCode)
	}
	// Another session's host, or Launchway's own, never serves this session.
	for _, h := range []string{hostLabel(out.ID) + ".pods.test", "pods.test", "127.0.0.1:1", ""} {
		host := h
		if resp, _ = get(host, forwardPathPrefix+out2.ID+"/hello"); resp.StatusCode != 404 {
			t.Errorf("host %q served the session: %d", h, resp.StatusCode)
		}
	}
	if resp, _ = get("x.pods.test", "/api/v1/info"); resp.StatusCode != 404 {
		t.Errorf("the forward origin served something other than a pod: %d", resp.StatusCode)
	}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp})
	// The person signs out: within the minute the port closes.
	if _, err := ie.eng2.EndSession(auth.Hash(cookieValue)); err != nil {
		t.Fatal(err)
	}
	forwardChecked.Delete(out.ID)
	if resp, _ = c.do(t, "GET", base+"/hello", "", "Cookie", fc); resp.StatusCode != 403 {
		t.Errorf("the port stayed open after sign-out: %d", resp.StatusCode)
	}
	if s, _ := ie.eng2.SessionOf(out.ID); s == nil || s.State == engine.InspectTaken {
		t.Errorf("the session was not ended: %+v", s)
	}
}

func mustJSON(t *testing.T, s string, v any) {
	t.Helper()
	if err := json.Unmarshal([]byte(s), v); err != nil {
		t.Fatalf("%v in %q", err, s)
	}
}

// A shell through the API: refused where the grant is read-only and a command or a debug container
// is asked for; opened otherwise; typed input is gone once delivered; the Logbook has what it was
// asked to do and what it carried; the recording is found by the session's id, and goes when it is old.
func TestShellSessionAuditRecordingAndReadOnly(t *testing.T) {
	pods := &echoPods{}
	ie := setupInspectWith(t, argocd.Inspect{Read: true, Exec: true, Debug: true, DebugImages: []string{"tools@sha256:abc"}}, false, pods)
	tgt, err := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	if err != nil {
		t.Fatal(err)
	}
	pol, _ := auth.NewPolicy([]auth.Binding{{User: "ada", Role: auth.Operator}, {User: "rae", Role: auth.Operator}, {User: "root", Role: auth.Admin}})
	wp, err := auth.NewWorkloadPolicy([]auth.WorkloadGrant{
		{User: "ada", Permissions: []string{auth.AccessShell, auth.AccessDebug}, Airfields: []string{tgt.Target}},
		{User: "rae", Permissions: []string{auth.AccessShell, auth.AccessDebug}, Airfields: []string{tgt.Target}, ReadOnly: true},
	}, auth.WorkloadLimits{Record: true})
	if err != nil {
		t.Fatal(err)
	}
	ie.api.Auth = &Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp})
	now := time.Now()
	sign := func(user string) string {
		v := user + "-session"
		if err := ie.eng2.SignIn(user, nil, engine.Profile{}, auth.Hash(v), now.UnixMilli(), now.Add(time.Hour).UnixMilli(), 0); err != nil {
			t.Fatal(err)
		}
		return sessionCookie + "=" + v
	}
	ada, rae, root := sign("ada"), sign("rae"), sign("root")
	c := newNoRedirect()
	open := ie.srv2.URL + "/api/v1/runs/" + ie.runID + "/deployments/" + ie.dep + "/access/sessions"
	// Read-only: no command, no debug container, whichever way it came to be read-only.
	for name, tc := range map[string]struct{ cookie, body string }{
		"grant, command": {rae, `{"kind":"exec","pod":"shop-bbb-1","command":["sh","-c","id"]}`},
		"grant, debug":   {rae, `{"kind":"debug","pod":"shop-bbb-1","image":"tools@sha256:abc"}`},
		"asked, command": {ada, `{"kind":"exec","pod":"shop-bbb-1","read_only":true,"command":["id"]}`},
		"asked, debug":   {ada, `{"kind":"debug","pod":"shop-bbb-1","read_only":true,"image":"tools@sha256:abc"}`},
	} {
		if resp, body := c.do(t, "POST", open, tc.body, "Cookie", tc.cookie); resp.StatusCode != 400 {
			t.Errorf("%s: %d %s", name, resp.StatusCode, body)
		}
	}
	resp, body := c.do(t, "POST", open, `{"kind":"exec","pod":"shop-bbb-1","container":"","tty":true}`, "Cookie", ada)
	if resp.StatusCode != 201 {
		t.Fatalf("opening a shell: %d %s", resp.StatusCode, body)
	}
	var out SessionOut
	mustJSON(t, body, &out)
	if !out.Recorded {
		t.Fatalf("%+v", out)
	}
	in := ie.srv2.URL + "/api/v1/access/sessions/" + out.ID + "/input"
	if resp, _ = c.do(t, "POST", in, `{"i":"d2hvYW1pCg=="}`, "Cookie", ada); resp.StatusCode != 204 {
		t.Fatalf("typing: %d", resp.StatusCode)
	}
	waitUntil(t, "the shell to echo", func() bool {
		rows, _ := ie.eng2.SessionOutput(out.ID, 1000)
		return strings.Contains(frameText(chunkRows(rows)), "# whoami")
	})
	// What was typed is not kept once the runner has it.
	waitUntil(t, "typed input to be forgotten", func() bool {
		rows, _ := ie.eng2.SessionInputKept(out.ID)
		return rows == 0
	})
	if resp, _ = c.do(t, "DELETE", ie.srv2.URL+"/api/v1/access/sessions/"+out.ID, "", "Cookie", ada); resp.StatusCode != 204 {
		t.Fatalf("closing: %d", resp.StatusCode)
	}
	var start, end string
	waitUntil(t, "the audit log", func() bool {
		start, end = "", ""
		es, _ := ie.eng2.AuditLog(engine.AuditFilter{Limit: 200})
		for _, e := range es {
			if strings.Contains(e.Detail, out.ID) {
				switch e.Action {
				case "access.session_start":
					start = e.Detail
				case "access.session_end":
					end = e.Detail
				}
			}
		}
		return start != "" && end != ""
	})
	for _, want := range []string{"exec on shop-bbb-1", "read-only false", "recorded true"} {
		if !strings.Contains(start, want) {
			t.Errorf("session_start lacks %q: %s", want, start)
		}
	}
	for _, want := range []string{"bytes in ", "out ", "recording access-recordings/"} {
		if !strings.Contains(end, want) {
			t.Errorf("session_end lacks %q: %s", want, end)
		}
	}
	// The recording is found by the session's id, by an administrator only.
	rec := ie.srv2.URL + "/api/v1/access/sessions/" + out.ID + "/recording"
	if resp, _ = c.do(t, "GET", rec, "", "Cookie", ada); resp.StatusCode != 403 {
		t.Errorf("the person read their own recording: %d", resp.StatusCode)
	}
	resp, body = c.do(t, "GET", rec, "", "Cookie", root)
	if resp.StatusCode != 200 || !strings.Contains(body, `"version":2`) || !strings.Contains(body, "# whoami") {
		t.Fatalf("recording: %d %q", resp.StatusCode, body)
	}
	// Old recordings go; the session's own row is no longer needed to find or lose one.
	time.Sleep(20 * time.Millisecond) // the index is kept to the millisecond
	n, err := ie.eng2.PruneRecordings(context.Background(), time.Nanosecond)
	if err != nil || n != 1 {
		t.Fatalf("pruned %d: %v", n, err)
	}
	if resp, _ = c.do(t, "GET", rec, "", "Cookie", root); resp.StatusCode != 404 {
		t.Errorf("a pruned recording is still served: %d", resp.StatusCode)
	}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func chunkRows(in []engine.SessionChunk) []engine.InspectChunkRow {
	out := make([]engine.InspectChunkRow, len(in))
	for i, c := range in {
		out[i] = engine.InspectChunkRow{Body: c.Body}
	}
	return out
}

// Taking a grant away ends a shell too, within the re-check, without the person's terminal being open.
func TestRevokingTheGrantEndsAShell(t *testing.T) {
	old := forwardRecheck
	forwardRecheck = 200 * time.Millisecond
	defer func() { forwardRecheck = old }()
	ie := setupInspectWith(t, argocd.Inspect{Read: true, Exec: true}, false, &echoPods{})
	tgt, _ := ie.eng2.InspectTargetOf(ie.runID, ie.dep)
	pol, _ := auth.NewPolicy([]auth.Binding{{User: "ada", Role: auth.Operator}})
	grant := []auth.WorkloadGrant{{User: "ada", Permissions: []string{auth.AccessShell}, Airfields: []string{tgt.Target}}}
	wp, _ := auth.NewWorkloadPolicy(grant, auth.WorkloadLimits{Record: false})
	ie.api.Auth = &Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp})
	now := time.Now()
	if err := ie.eng2.SignIn("ada", nil, engine.Profile{}, auth.Hash("v"), now.UnixMilli(), now.Add(time.Hour).UnixMilli(), 0); err != nil {
		t.Fatal(err)
	}
	c := newNoRedirect()
	resp, body := c.do(t, "POST", ie.srv2.URL+"/api/v1/runs/"+ie.runID+"/deployments/"+ie.dep+"/access/sessions", `{"kind":"exec","pod":"shop-bbb-1"}`, "Cookie", sessionCookie+"=v")
	if resp.StatusCode != 201 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	var out SessionOut
	mustJSON(t, body, &out)
	empty, _ := auth.NewWorkloadPolicy(nil, auth.WorkloadLimits{})
	ie.api.Reconfigure(Live{Policy: pol, Workload: empty})
	waitUntil(t, "the shell to end", func() bool {
		s, _ := ie.eng2.SessionOf(out.ID)
		return s != nil && s.State != engine.InspectTaken && s.State != engine.InspectPending
	})
}

// The grants an administrator reads: who, which environments, which permissions; only an administrator reads them, and a
// pattern is told apart from an exact name, because only an exact name reaches production.
func TestGrantsListForAdministrators(t *testing.T) {
	ie := setupInspectWith(t, argocd.Inspect{Read: true}, false, &echoPods{})
	pol, _ := auth.NewPolicy([]auth.Binding{{User: "ada", Role: auth.Operator}, {User: "root", Role: auth.Admin}})
	wp, err := auth.NewWorkloadPolicy([]auth.WorkloadGrant{
		{Group: "developers", Permissions: []string{auth.AccessView, auth.AccessShell}, Airfields: []string{"dev-*", "staging"}, ReadOnly: true},
	}, auth.WorkloadLimits{Record: true})
	if err != nil {
		t.Fatal(err)
	}
	ie.api.Auth = &Auth{Policy: pol, IdleTimeout: time.Hour, Lifetime: time.Hour}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp})
	now := time.Now()
	sign := func(user string) string {
		v := user + "-session"
		if err := ie.eng2.SignIn(user, nil, engine.Profile{}, auth.Hash(v), now.UnixMilli(), now.Add(time.Hour).UnixMilli(), 0); err != nil {
			t.Fatal(err)
		}
		return sessionCookie + "=" + v
	}
	ada, root := sign("ada"), sign("root")
	c := newNoRedirect()
	u := ie.srv2.URL + "/api/v1/access/grants"
	if resp, _ := c.do(t, "GET", u, ""); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
	if resp, _ := c.do(t, "GET", u, "", "Cookie", ada); resp.StatusCode != 403 {
		t.Fatalf("an operator read the grants: %d", resp.StatusCode)
	}
	resp, body := c.do(t, "GET", u, "", "Cookie", root)
	if resp.StatusCode != 200 {
		t.Fatalf("administrator: %d %s", resp.StatusCode, body)
	}
	var got GrantsOut
	mustJSON(t, body, &got)
	if len(got.Grants) != 1 || got.Grants[0].Group != "developers" || !got.Grants[0].ReadOnly || len(got.Grants[0].ProductionExact) != 1 || got.Grants[0].ProductionExact[0] != "staging" || !got.Limits.Record {
		t.Fatalf("%+v", got)
	}
}
