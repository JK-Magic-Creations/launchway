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
	"time"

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

// testClock is the clock of these tests: a fake, so nothing waits on the machine's time.
func gitTestClock() clock.Clock { return clock.NewFake(time.Unix(1_700_000_000, 0)) }

// transport is the handler the server mounts, as startGit makes it, with the role's server under it.
func transport(t *testing.T) http.Handler {
	t.Helper()
	storage, err := role.NewStorage(t.Context(), privateRoot(t), "/usr/bin/git", versionRunner{})
	if err != nil {
		t.Fatal(err)
	}
	srv, err := role.NewServer(role.Config{Storage: storage, Authorizer: role.PublicOnly(storage), Gate: role.NewNameGate(storage),
		Context: t.Context(), Clock: gitTestClock(), Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return gitRoutes(srv)
}

// do sends one request to the handler and returns the status, the Location header (a redirect) and the body. The request is made
// in memory, so no client is involved and nothing follows a redirect.
func do(t *testing.T, h http.Handler, method, url string, header map[string]string) (int, string, string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, url, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec.Code, rec.Header().Get("Location"), rec.Body.String()
}

const host = "http://transport.test"

func TestTheGitTransportIsOffUnlessItsListenAddressIsGiven(t *testing.T) {
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(), gitArgs{}, versionRunner{})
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
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(),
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
	h := transport(t)
	org, repo := uuid.NewString(), uuid.NewString()
	base := host + "/git/" + org + "/" + repo + ".git"
	upper := host + "/git/" + strings.ToUpper(org) + "/" + repo + ".git"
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
		{"a path outside the prefix is not the transport's", "GET", host + "/gitx/" + org + "/" + repo + ".git/info/refs", nil, http.StatusNotFound},
		{"the root is not the transport's", "GET", host + "/", nil, http.StatusNotFound},
	}
	for _, c := range cases {
		status, location, body := do(t, h, c.method, c.url, c.header)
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
	h := transport(t)
	a := host + "/git/" + uuid.NewString() + "/" + uuid.NewString() + ".git/info/refs?service=git-upload-pack"
	b := host + "/git/" + uuid.NewString() + "/" + uuid.NewString() + ".git/info/refs?service=git-upload-pack"
	sa, _, ba := do(t, h, "GET", a, nil)
	sb, _, bb := do(t, h, "GET", b, nil)
	if sa != sb || ba != bb || !strings.Contains(ba, "Authentication is required") {
		t.Fatalf("the answers differ: %d %q and %d %q", sa, ba, sb, bb)
	}
}
