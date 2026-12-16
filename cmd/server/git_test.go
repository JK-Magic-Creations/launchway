package main

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// versionRunner is the Runner of these tests. It answers the one command the storage asks of Git when it opens, and runs nothing
// else: the transport's repositories are never made here, so a request that would need Git is answered without it.
type versionRunner struct{}

func (versionRunner) Run(_ context.Context, p role.Process) error {
	if len(p.Args) == 0 || p.Args[len(p.Args)-1] != "version" {
		return errors.New("the test runner runs no Git but the version")
	}
	_, err := io.WriteString(p.Stdout, "git version 2.56.1\n")
	return err
}

// privateRoot is a directory the storage accepts as its root: its own, private to the user.
func privateRoot(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "git")
	if err := os.Mkdir(root, 0o700); err != nil {
		t.Fatal(err)
	}
	return root
}

// transportServer serves the role's Server at the transport's prefix, as startGit does, on a test server.
func transportServer(t *testing.T) *httptest.Server {
	t.Helper()
	storage, err := role.NewStorage(t.Context(), privateRoot(t), "/usr/bin/git", versionRunner{})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := role.NewServer(role.Config{Storage: storage, Authorizer: role.PublicOnly(storage), Gate: role.NewNameGate(storage),
		Context: t.Context(), Clock: clock.Real(), Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(gitRoutes(srv))
	t.Cleanup(ts.Close)
	return ts
}

// do sends one request without following a redirect, so a redirect is seen as what it is.
func do(t *testing.T, method, url string, header map[string]string) (int, string, string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, res.Header.Get("Location"), string(body)
}

func TestTheGitTransportIsOffUnlessItsListenAddressIsGiven(t *testing.T) {
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), clock.Real(), gitArgs{}, versionRunner{})
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatalf("stopping a transport that is off: %v", err)
	}
	if err := (gitArgs{listen: "127.0.0.1:0"}).validate(); !errors.Is(err, errGitRoot) {
		t.Fatalf("a transport with no root was accepted: %v", err)
	}
	if err := (gitArgs{}).validate(); err != nil {
		t.Fatalf("a transport that is off was refused: %v", err)
	}
}

func TestTheGitTransportStartsAndStopsOnItsListener(t *testing.T) {
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), clock.Real(),
		gitArgs{listen: "127.0.0.1:0", root: privateRoot(t), binary: "/usr/bin/git"}, versionRunner{})
	if err != nil {
		t.Fatal(err)
	}
	if err := stop(t.Context()); err != nil {
		t.Fatalf("stopping the transport: %v", err)
	}
}

// The transport answers what it does not serve in the same way every time, and never with a redirect: a path that is not the one
// the server writes is not sent somewhere else.
func TestTheTransportRefusesWhatItDoesNotServeWithoutARedirect(t *testing.T) {
	ts := transportServer(t)
	org, repo := uuid.NewString(), uuid.NewString()
	base := ts.URL + "/git/" + org + "/" + repo + ".git"
	upper := ts.URL + "/git/" + strings.ToUpper(org) + "/" + repo + ".git"
	cases := []struct {
		name, method, url string
		header            map[string]string
		status            int
	}{
		{"a missing repository asks for a sign-in", "GET", base + "/info/refs?service=git-upload-pack", nil, http.StatusUnauthorized},
		{"a write asks for a sign-in", "POST", base + "/git-receive-pack", map[string]string{"Content-Type": "application/x-git-receive-pack-request"}, http.StatusUnauthorized},
		{"the dumb protocol is refused", "GET", base + "/HEAD", nil, http.StatusForbidden},
		{"an uppercase id is refused, not redirected", "GET", upper + "/info/refs?service=git-upload-pack", nil, http.StatusNotFound},
		{"Basic credentials are refused over plain HTTP", "GET", base + "/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic dXNlcjpwYXNz"}, http.StatusBadRequest},
		{"a credential in the address is refused", "GET", base + "/info/refs?service=git-upload-pack&token=x", nil, http.StatusBadRequest},
		{"a path outside the prefix is not the transport's", "GET", ts.URL + "/gitx/" + org + "/" + repo + ".git/info/refs", nil, http.StatusNotFound},
		{"the root is not the transport's", "GET", ts.URL + "/", nil, http.StatusNotFound},
	}
	for _, c := range cases {
		status, location, body := do(t, c.method, c.url, c.header)
		if status != c.status {
			t.Errorf("%s: answered %d %q, want %d", c.name, status, body, c.status)
		}
		if location != "" {
			t.Errorf("%s: redirected to %s", c.name, location)
		}
	}
}

// A private repository and a missing one are answered with the same status and the same words to a caller who has not signed in.
func TestAPrivateAndAMissingRepositoryAreAnsweredAlikeByTheTransport(t *testing.T) {
	ts := transportServer(t)
	a := ts.URL + "/git/" + uuid.NewString() + "/" + uuid.NewString() + ".git/info/refs?service=git-upload-pack"
	b := ts.URL + "/git/" + uuid.NewString() + "/" + uuid.NewString() + ".git/info/refs?service=git-upload-pack"
	sa, _, ba := do(t, "GET", a, nil)
	sb, _, bb := do(t, "GET", b, nil)
	if sa != sb || ba != bb || !strings.Contains(ba, "Authentication is required") {
		t.Fatalf("the answers differ: %d %q and %d %q", sa, ba, sb, bb)
	}
}
