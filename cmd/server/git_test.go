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

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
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

// transport is the door-wrapped handler the server mounts, with the real module and a fake Git runner under it.
func transport(t *testing.T) http.Handler {
	t.Helper()
	return newGitDoorWorld(t).handler(t)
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
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(), gitArgs{}, versionRunner{}, nil)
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
	world := newGitDoorWorld(t)
	stop, err := startGit(t.Context(), slog.New(slog.DiscardHandler), gitTestClock(),
		gitArgs{listen: "127.0.0.1:0", root: privateRoot(t), binary: "/usr/bin/git"}, versionRunner{}, world.wrap(t, nil, api.DenyAll()))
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
	org, repo := "acme", "missing"
	base := host + "/" + org + "/" + repo + ".git"
	encoded := host + "/" + org + "/%6dissing.git"
	cases := []struct {
		name, method, url string
		header            map[string]string
		status            int
	}{
		{"a missing repository asks for a sign-in", "GET", base + "/info/refs?service=git-upload-pack", nil, http.StatusUnauthorized},
		{"a write asks for a sign-in", "POST", base + "/git-receive-pack", map[string]string{"Content-Type": "application/x-git-receive-pack-request"}, http.StatusUnauthorized},
		{"the dumb protocol is refused", "GET", base + "/HEAD", nil, http.StatusForbidden},
		{"an unknown ref service is refused before lookup", "GET", base + "/info/refs?service=other", nil, http.StatusForbidden},
		{"a ref advertisement with the wrong method is refused", "POST", base + "/info/refs?service=git-upload-pack", nil, http.StatusMethodNotAllowed},
		{"an escaped name is refused, not redirected", "GET", encoded + "/info/refs?service=git-upload-pack", nil, http.StatusBadRequest},
		{"Basic credentials are refused over plain HTTP", "GET", base + "/info/refs?service=git-upload-pack", map[string]string{"Authorization": "Basic dXNlcjpwYXNz"}, http.StatusBadRequest},
		{"a credential in the address is refused", "GET", base + "/info/refs?service=git-upload-pack&token=x", nil, http.StatusBadRequest},
		{"the old /git/ prefix is gone", "GET", host + "/git/" + org + "/" + repo + ".git/info/refs?service=git-upload-pack", nil, http.StatusNotFound},
		{"a path that is no address is not the transport's", "GET", host + "/" + org + "/" + repo + "/readme", nil, http.StatusNotFound},
		{"a reserved word names no Organization, so it finds no repository", "GET", host + "/api/" + repo + ".git/info/refs?service=git-upload-pack", nil, http.StatusUnauthorized},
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
	world := newGitDoorWorld(t)
	world.create(t, "private", gitmodule.Private)
	h := world.handler(t)
	a := host + "/acme/private/info/refs?service=git-upload-pack"
	b := host + "/acme/missing.git/info/refs?service=git-upload-pack"
	sa, _, ba := do(t, h, "GET", a, nil)
	sb, _, bb := do(t, h, "GET", b, nil)
	if sa != sb || ba != bb || !strings.Contains(ba, "Authentication is required") {
		t.Fatalf("the answers differ: %d %q and %d %q", sa, ba, sb, bb)
	}
}

// The address of the server's own Git is held to the one rule before anything is opened, so an operator who writes it wrong is told at
// the start, and no mirror push is left with no source for it: a value a correct installation does not write is refused.
func TestAPublicGitAddressTheRuleRefusesStopsTheStart(t *testing.T) {
	for _, ok := range []string{"", "https://git.example.com", "https://git.example.com/", "https://example.com/git", "https://example.com:8443/scm/git"} {
		if err := (gitArgs{publicURL: ok}).validate(); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://git.example.com", "https://example.com/git/", "https://user@example.com", "https://example.com/git?x=1", "https://example.com/git#f",
		"https://example.com/git/..", "https://example.com//git", "HTTPS://example.com", "https://:443/git", "git.example.com"} {
		err := (gitArgs{publicURL: bad}).validate()
		if err == nil {
			t.Errorf("%q: the start was not refused", bad)
		}
		if _, err = gitmodule.New(gitmodule.Config{CloneBase: bad}); err == nil {
			t.Errorf("the module was made for %q", bad)
		}
	}
}
