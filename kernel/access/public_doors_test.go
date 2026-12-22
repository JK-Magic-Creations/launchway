package access_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// Bodies that never arrive stop nobody: they hold no place a request runs in, one address's share is made room in by
// dropping its own oldest, and each is given little time.
func TestHangingBodiesDoNotStopSignIn(t *testing.T) {
	w := newWorld(t)
	w.anonymousAtOnce = 4
	s := w.server()
	hs := httptest.NewServer(s.srv)
	t.Cleanup(hs.Close)
	var conns []net.Conn
	for range 100 {
		conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", hs.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if cerr := conn.Close(); cerr != nil {
				t.Log(cerr)
			}
		})
		if _, err = fmt.Fprint(conn, "POST /v1/access/member/sign-in/start HTTP/1.1\r\nHost: launchway.test\r\nContent-Type: application/json\r\nContent-Length: 40\r\n\r\n{"); err != nil {
			t.Fatal(err)
		}
		conns = append(conns, conn)
	}
	if got := s.do(newBrowser("192.0.2.200"), "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": "acme"}); got.status != 200 {
		t.Errorf("sign-in start while a hundred bodies hang: %d %s", got.status, got.body)
	}
	// The first was dropped for the address's later ones; the last is told after its short time.
	for _, at := range []int{0, len(conns) - 1} {
		if line := statusLine(t, conns[at]); line != "HTTP/1.1 408 Request Timeout" {
			t.Errorf("hanging body %d: %q", at, line)
		}
	}
}

// statusLine reads the status line of the answer on a connection, waiting no longer than five seconds.
func statusLine(t *testing.T, conn net.Conn) string {
	t.Helper()
	answered := make(chan string, 1)
	task := spawn.Go(t.Context(), "test-read-status", func(context.Context) error {
		line, err := bufio.NewReader(conn).ReadString('\n')
		answered <- strings.TrimSpace(line)
		return err
	})
	select {
	case line := <-answered:
		if err := task.Wait(t.Context()); err != nil {
			t.Error(err)
		}
		return line
	case <-time.After(5 * time.Second):
		t.Error("no answer in five seconds")
		return ""
	}
}

// Junk tries from a site, at codes there are none of, never refuse the right code: a site's count is of one code.
func TestJunkTriesOfASiteDoNotRefuseTheRightCode(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 120 {
		b := newBrowser(fmt.Sprintf("[2001:db8:7:%x::1]", i))
		s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": "lwc_" + strings.Repeat("A", 52)})
	}
	if got := s.do(newBrowser("[2001:db8:7:ffff::1]"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("the right code after junk from the site: %d %s", got.status, got.body)
	}
}

// Many networks of one IPv6 site guessing at a code are compared no more often than the site's allowance, and another site is
// not held up.
func TestOneSitesNetworksShareTheTriesOfACode(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	code, err := s.svc.IssueSetupCode(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 80 {
		b := newBrowser(fmt.Sprintf("[2001:db8:7:%x::1]", i))
		if got := s.do(b, "POST", "/v1/access/setup/start", map[string]string{"code": wrongCode(code)}); got.status != 401 {
			t.Fatalf("a wrong try: %d %s", got.status, got.body)
		}
	}
	if n := w.kinds()[access.KindCodeRefused]; n != 10*access.CodeTriesFree {
		t.Errorf("%d tries were compared, want %d", n, 10*access.CodeTriesFree)
	}
	if got := s.do(newBrowser("[2001:db8:8::1]"), "POST", "/v1/access/setup/start", map[string]string{"code": code}); got.status != 200 {
		t.Errorf("another site: %d %s", got.status, got.body)
	}
}

// A flood of junk session cookies, which each cost a read, leaves the places of the sessions lately found good.
func TestJunkSessionCookiesDoNotStarveGoodOnes(t *testing.T) {
	w := newWorld(t)
	s := w.server()
	b := newBrowser("192.0.2.201")
	s.setup(b, webauthntest.New(origin, "launchway.test"))
	stale := func() { w.clk.Advance(2 * time.Minute) }
	stale()
	if got := s.do(b, "GET", "/v1/access/me", nil); got.status != 200 {
		t.Fatalf("me: %d %s", got.status, got.body)
	}
	stale()
	release := s.svc.HoldOpenReads()
	defer release()
	junk := newBrowser("192.0.2.202")
	junk.cookies[access.SessionCookie] = access.NewTokenText(t)
	if got := s.do(junk, "GET", "/v1/access/me", nil); got.status != 503 {
		t.Errorf("junk with no place left to it: %d %s", got.status, got.body)
	}
	got := s.do(b, "GET", "/v1/access/me", nil)
	var me struct{ Operator string }
	if got.status != 200 || json.Unmarshal(got.body, &me) != nil || me.Operator == "" {
		t.Errorf("a good session during the flood: %d %s", got.status, got.body)
	}
}
