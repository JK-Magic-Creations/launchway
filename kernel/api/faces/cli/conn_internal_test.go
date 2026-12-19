package cli

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// A path from a contract that turns the server's address into another host's is refused before anything is sent, and the token with it:
// "@evil.example/..." makes the server a user name, ".evil.example/..." makes it a part of another host, and a query, a fragment or a
// path that is not under /v1/ is not the operation's.
func TestAPathThatChangesTheHostIsRefusedBeforeAnythingIsSent(t *testing.T) {
	var got int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		got++
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)
	client, err := newClient()
	if err != nil {
		t.Fatal(err)
	}
	for _, server := range []string{srv.URL, "https://good.example", "https://good.example:8443"} {
		c := &conn{server: server, token: "token-value-never-sent", version: "test", client: client}
		for _, path := range []string{"@evil.example/v1/x", ".evil.example/v1/x", ":99/v1/x", "/@evil.example/v1/x"[1:], "/v1/x?a=b", "/v1/x#f", "/x/v1", "/../v1/x", "//evil.example/v1/x", ""} {
			if _, err = c.send(t.Context(), faces.Request{Method: "GET", Path: path, Header: http.Header{}, Query: url.Values{}}); !errors.Is(err, ErrWrongHost) {
				t.Errorf("%s + %q: %v", server, path, err)
			}
		}
	}
	if got != 0 {
		t.Errorf("the server was sent %d requests", got)
	}
	c := &conn{server: srv.URL, version: "test", client: client}
	res, err := c.send(t.Context(), faces.Request{Method: "GET", Path: "/v1/x", Header: http.Header{}, Query: url.Values{"a": {"b"}}})
	if err != nil || res.status != 200 || got != 1 {
		t.Errorf("an ordinary path: %v %v %d", res.status, err, got)
	}
}

func TestOwnershipIsTheRunningUsers(t *testing.T) {
	info, err := os.Stat(t.TempDir())
	if err != nil || !ownedByUser(info, false) {
		t.Errorf("a folder the test made is not its own: %v", err)
	}
	other, err := os.Stat("/etc/passwd")
	if err != nil {
		t.Fatal(err)
	}
	if want := os.Geteuid() == 0; ownedByUser(other, false) != want {
		t.Errorf("/etc/passwd belongs to root, and the user is %d", os.Geteuid())
	}
	if !ownedByUser(other, true) {
		t.Error("a file of root was refused where root is allowed")
	}
}
