package main

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
)

// token is a token-shaped text made at run time, so no literal of one is in the source.
func token() string { return "lws_" + strings.Repeat("Ab3Xy", 12) }

// server is a server with the committed contract and one operation that needs the token.
func server(t *testing.T, seen *[]string) *httptest.Server {
	t.Helper()
	data, err := os.ReadFile("../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := faces.Build(data)
	if err != nil {
		t.Fatal(err)
	}
	contract, err := cat.Document().JSON()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		reply := func(status int, body []byte) {
			w.WriteHeader(status)
			if _, err := w.Write(body); err != nil {
				t.Error(err)
			}
		}
		if r.URL.Path == "/v1/openapi.json" {
			reply(http.StatusOK, contract)
			return
		}
		*seen = append(*seen, r.URL.Path+" "+r.Header.Get("Authorization"))
		if r.Header.Get("Authorization") != "Bearer "+token() {
			reply(http.StatusUnauthorized, []byte(`{"type":"about:blank","title":"Sign in","status":401,"code":"unauthenticated"}`))
			return
		}
		reply(http.StatusOK, []byte(`{"items":[{"id":"1","name":"payments","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x","updated_at":"y"}]}`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// output makes a file that stands for standard output and reads back what was written to it.
func output(t *testing.T) (*os.File, func() string) {
	t.Helper()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	return f, func() string {
		data, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func hostIn(t *testing.T, stdin string) (host, func() string, *strings.Builder) {
	t.Helper()
	out, read := output(t)
	var errOut strings.Builder
	config, cache := t.TempDir(), t.TempDir()
	return host{
		stdin: strings.NewReader(stdin), stdout: out, stderr: &errOut,
		configDir: func() (string, error) { return config, nil }, cacheDir: func() (string, error) { return cache, nil },
		build: func() (*debug.BuildInfo, bool) { return &debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, true },
	}, read, &errOut
}

// The program, entered as the user enters it, signs in with a token from standard input, keeps it in the user's folder, and a later
// command sends it and prints the answer; the exit code is the program's own.
func TestTheProgramSignsInAndRunsACommandThroughItsEntry(t *testing.T) {
	var seen []string
	srv := server(t, &seen)
	h, read, errOut := hostIn(t, token()+"\n")
	if code := h.run(t.Context(), []string{"auth", "login", "--server", srv.URL, "--org", "acme", "--token-stdin"}); code != 0 {
		t.Fatalf("login: %d %s", code, errOut)
	}
	h.stdin = strings.NewReader("")
	if code := h.run(t.Context(), []string{"git", "list-repositories", "--output", "json"}); code != 0 || !strings.Contains(read(), `"payments"`) {
		t.Fatalf("list: %d %q %s", code, read(), errOut)
	}
	if len(seen) == 0 || !strings.HasSuffix(seen[len(seen)-1], "Bearer "+token()) || strings.Contains(read()+errOut.String(), token()) {
		t.Errorf("the token was sent or shown wrongly: %v", seen)
	}
}

// A command that is not one is a usage error, exit code 2, said on standard error and not on standard output.
func TestAnUnknownCommandExitsWithTheUsageCode(t *testing.T) {
	var seen []string
	srv := server(t, &seen)
	h, read, errOut := hostIn(t, "")
	if code := h.run(t.Context(), []string{"nonesuch", "--server", srv.URL}); code != 2 || read() != "" || errOut.Len() == 0 {
		t.Errorf("exit %d, out %q, err %q", code, read(), errOut)
	}
}

// With no folder for the user the program still runs, and a command that needs a token says so and exits 2.
func TestAUserWithNoFolderIsToldSoWhenACommandNeedsOne(t *testing.T) {
	var seen []string
	srv := server(t, &seen)
	h, _, errOut := hostIn(t, "")
	none := func() (string, error) { return "", errors.New("no home") }
	h.configDir, h.cacheDir = none, none
	if code := h.run(t.Context(), []string{"git", "list-repositories", "--server", srv.URL, "--org", "acme"}); code == 0 || errOut.Len() == 0 {
		t.Errorf("exit %d, err %q", code, errOut)
	}
}

func TestTheVersionIsTheBuildsOrDev(t *testing.T) {
	for _, c := range []struct {
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{&debug.BuildInfo{Main: debug.Module{Version: "v1.2.3"}}, true, "v1.2.3"},
		{&debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, true, "dev"},
		{&debug.BuildInfo{}, true, "dev"},
		{nil, false, "dev"},
	} {
		if got := versionOf(func() (*debug.BuildInfo, bool) { return c.info, c.ok }); got != c.want {
			t.Errorf("%+v is %q, want %q", c.info, got, c.want)
		}
	}
}

// Output is a terminal when standard output is a character device, and not when it is a file, a pipe or cannot be asked.
func TestOutputIsATerminalOnlyOnACharacterDevice(t *testing.T) {
	dev, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	}()
	file, _ := output(t)
	if !onTerminal(dev.Stat) || onTerminal(file.Stat) || onTerminal(func() (fs.FileInfo, error) { return nil, io.ErrClosedPipe }) {
		t.Error("the terminal was judged wrongly")
	}
}

func TestAFolderThatCannotBeFoundIsNone(t *testing.T) {
	if folder(func() (string, error) { return "/x", nil }) != "/x" || folder(func() (string, error) { return "/x", errors.New("no") }) != "" {
		t.Error("the folder was judged wrongly")
	}
}

func TestTheSystemHostReadsTheMachine(t *testing.T) {
	h := systemHost()
	if h.stdin != os.Stdin || h.stdout != os.Stdout || h.configDir == nil || h.cacheDir == nil || h.build == nil {
		t.Errorf("the system host: %+v", h)
	}
}

// The entry the program's main calls runs on this machine's streams; "version" needs no server and no folder, and says what the build
// is, with exit code 0.
func TestTheEntryRunsTheProgramOnThisMachine(t *testing.T) {
	if code := entry([]string{"version"}); code != 0 {
		t.Errorf("version exited with %d", code)
	}
	if code := entry([]string{"auth", "login", "--token", "x"}); code != 2 {
		t.Errorf("a token as an argument exited with %d", code)
	}
}
