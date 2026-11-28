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
	if !strings.HasPrefix(out.URL, forwardStartPrefix) || out.Recorded {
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
	if fwd == nil || !fwd.HttpOnly || fwd.SameSite != http.SameSiteStrictMode || fwd.Path != forwardPathPrefix+out.ID+"/" {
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
	if !strings.Contains(strings.Join(resp.Header.Values("Content-Security-Policy"), "|"), "sandbox") {
		t.Errorf("no sandbox: %q", resp.Header.Values("Content-Security-Policy"))
	}
	if resp, _ = c.do(t, "GET", base+"/go", "", "Cookie", fc); resp.Header.Get("Location") != forwardPathPrefix+out.ID+"/hello" {
		t.Errorf("redirect left the address: %q", resp.Header.Get("Location"))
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
	// With a separate origin set, the pod's page runs there, with its scripts, and only there.
	wp2, err := auth.NewWorkloadPolicy([]auth.WorkloadGrant{{User: "ada", Permissions: []string{auth.AccessForward}, Airfields: []string{tgt.Target}}}, auth.WorkloadLimits{ForwardOrigin: ie.srv2.URL})
	if err != nil {
		t.Fatal(err)
	}
	ie.api.Reconfigure(Live{Policy: pol, Workload: wp2})
	if resp, _ = c.do(t, "GET", base+"/app.js", "", "Cookie", fc, "Sec-Fetch-Mode", "no-cors"); resp.StatusCode != 200 || !strings.Contains(strings.Join(resp.Header.Values("Content-Security-Policy"), "|"), "allow-same-origin") {
		t.Errorf("on its own origin a pod's script is refused or unsandboxed: %d %v", resp.StatusCode, resp.Header.Values("Content-Security-Policy"))
	}
	req, _ := http.NewRequest("GET", base+"/hello", nil)
	req.Host = "other.example"
	req.Header.Set("Cookie", fc)
	if r2, err := c.c.Do(req); err != nil || r2.StatusCode != 404 {
		t.Errorf("a pod's page was served on another origin: %v %v", r2, err)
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
	waitUntil(t, "the Logbook", func() bool {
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
