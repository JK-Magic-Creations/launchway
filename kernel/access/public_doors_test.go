package access_test

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
)

// A body that does not arrive holds no place a request runs in: six of them leave sign-in open to everyone.
func TestHangingBodiesDoNotStopSignIn(t *testing.T) {
	w := newWorld(t)
	w.anonymousAtOnce = 4
	s := w.server()
	hs := httptest.NewServer(s.srv)
	t.Cleanup(hs.Close)
	for range 6 {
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
	}
	time.Sleep(300 * time.Millisecond) // the server has read what there is
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, hs.URL+"/v1/openapi.json", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := hs.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Errorf("the contract: %d", resp.StatusCode)
	}
	if got := s.do(newBrowser("192.0.2.200"), "POST", "/v1/access/member/sign-in/start", map[string]string{"organization": "acme"}); got.status != 200 {
		t.Errorf("sign-in start while six bodies hang: %d %s", got.status, got.body)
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
