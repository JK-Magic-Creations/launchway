package api_test

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// raw sends bytes on a plain connection and returns everything the server writes until it closes it or the deadline passes.
func (w *world) raw(payload string, hold bool) string {
	w.t.Helper()
	var dialer net.Dialer
	conn, err := dialer.DialContext(w.t.Context(), "tcp", strings.TrimPrefix(w.ts.URL, "http://"))
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(); cerr != nil {
			w.t.Log(cerr)
		}
	}()
	if err = conn.SetDeadline(time.Now().Add(20 * time.Second)); err != nil {
		w.t.Fatal(err)
	}
	if _, err = io.WriteString(conn, payload); err != nil {
		w.t.Fatal(err)
	}
	if !hold {
		if tcp, ok := conn.(*net.TCPConn); ok {
			if err = tcp.CloseWrite(); err != nil {
				w.t.Fatal(err)
			}
		}
	}
	out, err := io.ReadAll(conn)
	if err != nil {
		w.t.Logf("the read ended: %v", err)
	}
	return string(out)
}

func TestABodyLargerThanTheClassAllowsIsRefusedWhateverHowItIsSent(t *testing.T) {
	w := newWorld(t, options{})
	big := `{"name":"` + strings.Repeat("x", 1<<20) + `"}`
	if got := w.do("POST", thingsPath, "alice", big); got.status != 413 || got.code(t) != "payload_too_large" {
		t.Errorf("a declared length: %d", got.status)
	}
	req, err := http.NewRequestWithContext(t.Context(), "POST", w.ts.URL+thingsPath, io.NopCloser(strings.NewReader(big)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer alice")
	req.Header.Set("Content-Type", "application/json")
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if cerr := res.Body.Close(); cerr != nil {
		t.Error(cerr)
	}
	if res.StatusCode != 413 {
		t.Errorf("a chunked body of unknown length: %d", res.StatusCode)
	}
	if got := w.do("GET", whoamiPath, "alice", `{"a":1}`); got.status != 400 {
		t.Errorf("a body on a route that takes none: %d", got.status)
	}
	if w.things.created.Load() != 0 {
		t.Error("a refused body reached the handler")
	}
}

func TestMalformedBodiesAreRefusedBeforeTheHandlerSeesThem(t *testing.T) {
	w := newWorld(t, options{})
	cases := map[string]string{
		"not JSON":              `{"name":`,
		"an unknown field":      `{"name":"x","admin":true}`,
		"a repeated name":       `{"name":"x","name":"y"}`,
		"the wrong type":        `{"name":5}`,
		"a name that is empty":  `{"name":""}`,
		"a name too long":       `{"name":"` + strings.Repeat("n", 41) + `"}`,
		"null":                  `null`,
		"an array":              `[{"name":"x"}]`,
		"two values":            `{"name":"x"}{"name":"y"}`,
		"trailing text":         `{"name":"x"} x`,
		"nesting":               strings.Repeat(`{"a":`, 100) + `1` + strings.Repeat(`}`, 100),
		"text that is not UTF8": "{\"name\":\"\xff\xfe\"}",
		"nothing":               ``,
	}
	for name, body := range cases {
		got := w.do("POST", thingsPath, "alice", body)
		if got.status != 400 || got.code(t) != "invalid_request" {
			t.Errorf("%s: %d %s", name, got.status, got.body)
		}
	}
	if got := w.do("POST", thingsPath, "alice", `{"name":"x"}`, "Content-Type", "text/plain"); got.status != 415 {
		t.Errorf("a body that is not declared as JSON: %d", got.status)
	}
	if w.things.created.Load() != 0 {
		t.Errorf("a refused body reached the handler %d times", w.things.created.Load())
	}
}

func TestAViolationNamesTheFieldAndNeverTheValue(t *testing.T) {
	w := newWorld(t, options{})
	got := w.do("POST", thingsPath, "alice", `{"name":"`+strings.Repeat("S3CRET", 10)+`","extra":"HIDDEN"}`)
	if got.status != 400 || !strings.Contains(string(got.body), `"/extra"`) || strings.Contains(string(got.body), "S3CRET") || strings.Contains(string(got.body), "HIDDEN") {
		t.Errorf("%d %s", got.status, got.body)
	}
}

func TestPathParametersCannotTraverseOrSmuggle(t *testing.T) {
	w := newWorld(t, options{})
	for _, slug := range []string{"..", "%2e%2e", "a%2fb", "a%5cb", "%00", "ACME", "acme%20", "a.b", "-acme", "%e2%80%ae", strings.Repeat("a", 41)} {
		got := w.do("GET", "/v1/organizations/"+slug+"/whoami", "bob", "")
		if got.status != 400 && got.status != 404 {
			t.Errorf("%q: %d %s", slug, got.status, got.body)
		}
	}
	for _, path := range []string{"/v1/organizations/acme/things/..", "/v1/organizations/acme/things/not-a-uuid", "/v1/organizations/acme/things/%2e%2e%2fx", "/v1/organizations/acme//things", "/v1/organizations/acme/things/", "/v1/%2e%2e/health", "/v1/health/"} {
		got := w.do("PUT", path, "bob", `{"name":"x"}`, "If-Match", "*")
		if got.status != 400 && got.status != 404 && got.status != 405 {
			t.Errorf("%q: %d %s", path, got.status, got.body)
		}
	}
}

func TestAMethodTheRouteDoesNotTakeIsRefusedWithTheMethodsItDoes(t *testing.T) {
	w := newWorld(t, options{})
	for _, m := range []string{"PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "TRACE", "CONNECT"} {
		got := w.do(m, thingsPath, "alice", "")
		if got.status != 405 && got.status != 400 {
			t.Errorf("%s: %d", m, got.status)
		}
		if got.status == 405 && got.header.Get("Allow") != "GET, POST" {
			t.Errorf("%s: Allow is %q", m, got.header.Get("Allow"))
		}
	}
	if w.things.created.Load() != 0 {
		t.Error("a method confusion reached a handler")
	}
}

// The id of a request is the server's, never the caller's: a caller who sends the same id twice cannot make two entries of the
// ledger look like one request, nor take another request's id. What the caller sends is only a correlation for the logs.
func TestTheRequestIdOfTheLedgerIsTheServersNotTheCallers(t *testing.T) {
	w := newWorld(t, options{})
	seen := map[string]bool{}
	for range 2 {
		got := w.do("POST", thingsPath, "alice", `{"name":"chosen"}`, "X-Request-Id", "caller-id-0001")
		id := got.header.Get("X-Request-Id")
		if got.status != 201 || id == "caller-id-0001" || seen[id] || len(w.entriesOf(id)) != 1 {
			t.Errorf("a request that sent its own id: %d, answered as %q", got.status, id)
		}
		seen[id] = true
	}
	for _, r := range w.rec.Entries() {
		if r.Request == "caller-id-0001" {
			t.Errorf("an entry of the ledger carries the caller's id: %+v", r)
		}
	}
}

func TestARequestIdThatIsNotPlainIsReplacedAndAHeaderCannotBeInjected(t *testing.T) {
	w := newWorld(t, options{})
	for _, id := range []string{"caller-id-0001", "short", "has spaces in it", strings.Repeat("a", 65), "semi;colon;1234"} {
		if got := w.do("GET", "/v1/health", "", "", "X-Request-Id", id); got.header.Get("X-Request-Id") == id || len(got.header.Get("X-Request-Id")) != 36 {
			t.Errorf("id %q: %q", id, got.header.Get("X-Request-Id"))
		}
	}
	out := w.raw("GET /v1/health HTTP/1.1\r\nHost: x\r\nX-Request-Id: good-id-12345\r\nX-Evil: a\x00b\r\n\r\n", false)
	if !strings.HasPrefix(out, "HTTP/1.1 400") || strings.Contains(out, "good-id-12345") {
		t.Errorf("a header with a NUL byte: %.100q", out)
	}
	got := w.do("POST", thingsPath, "alice", `{"name":"crlf"}`)
	if got.status != 500 || got.header.Get("Set-Cookie") != "" || strings.Contains(string(got.body), "Set-Cookie") {
		t.Errorf("a header value with a line break was sent: %d %v", got.status, got.header)
	}
}

func TestAHandlerThatPanicsDoesNotTakeTheServerDown(t *testing.T) {
	w := newWorld(t, options{})
	for range 3 {
		if got := w.do("POST", thingsPath, "alice", `{"name":"panic"}`); got.status != 500 || got.code(t) != "internal_error" {
			t.Fatalf("panic: %d %s", got.status, got.body)
		}
	}
	if got := w.do("GET", whoamiPath, "alice", ""); got.status != 200 {
		t.Errorf("after the panics: %d", got.status)
	}
}

func TestAHandlerThatIgnoresCancellationIsAnsweredWhenTheTimeIsUp(t *testing.T) {
	w := newWorld(t, options{shortTimeout: true})
	got := w.do("POST", thingsPath, "alice", `{"name":"hold"}`)
	if got.status != 504 || got.code(t) != "timeout" {
		t.Errorf("a handler that never returns: %d %s", got.status, got.body)
	}
	<-w.things.started
	close(w.things.release)
	if again := w.do("GET", whoamiPath, "alice", ""); again.status != 200 {
		t.Errorf("after the timeout: %d", again.status)
	}
}

// A statement that ran past its timeout is a timeout either way, and the answer tells a read from a change: a change may still
// complete, a read changed nothing and is narrowed or tried again.
func TestATimeoutOfAReadSaysNothingChanged(t *testing.T) {
	w := newWorld(t, options{})
	read := w.do("GET", thingsPath+"?limit=4", "alice", "")
	if read.status != 504 || read.code(t) != "timeout" || read.problem(t)["detail"] != api.TimeoutOfARead {
		t.Errorf("a read: %d %s", read.status, read.body)
	}
	change := w.do("POST", thingsPath, "alice", `{"name":"slow"}`)
	if change.status != 504 || change.code(t) != "timeout" || change.problem(t)["detail"] != api.TimeoutOfAChange {
		t.Errorf("a change: %d %s", change.status, change.body)
	}
}

func TestASlowClientIsCutOffAndTheHandlerIsNeverRun(t *testing.T) {
	w := newWorld(t, options{shortTimeout: true})
	head := "POST " + thingsPath + " HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer alice\r\nContent-Type: application/json\r\nContent-Length: 100\r\n\r\n{\"name\":"
	out := w.raw(head, true)
	if !strings.HasPrefix(out, "HTTP/1.1 408") && !strings.HasPrefix(out, "HTTP/1.1 504") && out != "" {
		t.Errorf("a client that stops sending: %.80q", out)
	}
	if w.things.created.Load() != 0 {
		t.Error("a request that was never finished reached the handler")
	}
}

func TestAClientThatLeavesWithoutABodyOnABodyRouteIsRefused(t *testing.T) {
	w := newWorld(t, options{})
	got := w.do("POST", thingsPath, "alice", "")
	if got.status != 400 {
		t.Errorf("no body: %d %s", got.status, got.body)
	}
	if got = w.do("POST", thingsPath, "alice", string(bytes.Repeat([]byte(" "), 10))); got.status != 400 {
		t.Errorf("a body of spaces: %d", got.status)
	}
}
