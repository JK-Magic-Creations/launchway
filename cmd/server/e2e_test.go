package main

import (
	"bufio"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// stepTime bounds each step of the end-to-end test that runs a program to its end.
const stepTime = 5 * time.Minute

// runStep runs a program to its end with the test's environment, and fails the test when it fails.
func runStep(t *testing.T, root, dir, program string, args ...string) string {
	t.Helper()
	res, err := proc.Run(t.Context(), proc.Command{Program: program, Args: args, Env: testlib.Env(root), Dir: dir, Timeout: stepTime})
	if err != nil {
		t.Fatalf("%s %v: %v\n%s%s", filepath.Base(program), args, err, res.Stdout, res.Stderr)
	}
	return string(res.Stdout)
}

// webDist is the web application the end-to-end test serves: the real one, built here with the pinned Node.js and packages when
// they are installed (make tools), else the small application of testdata/web. The test logs which.
func webDist(t *testing.T, root string) string {
	t.Helper()
	node := filepath.Join(root, "bin", "tools", "web", "node", "bin", "node")
	vite := filepath.Join(root, "web", "node_modules", "vite", "bin", "vite.js")
	for _, f := range []string{node, vite} {
		if _, err := os.Stat(f); err != nil {
			t.Logf("web files: the test application (testdata/web): %s is not installed", filepath.Base(f))
			return testWebDir(t)
		}
	}
	dist := filepath.Join(t.TempDir(), "dist")
	runStep(t, root, filepath.Join(root, "web"), node, vite, "build", "--logLevel", "warn", "--outDir", dist, "--emptyOutDir")
	t.Log("web files: the web application, built by this test")
	return dist
}

// e2eFiles writes the secrets of a server on a fresh database and returns their directory and the server's command line.
func e2eFiles(t *testing.T, app, owner, dist string) (string, []string) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"owner": owner, "db": app, "erase": testlib.EraseURL(t, app), "cursor": strings.Repeat("k", 32),
		"keyring": `{"keys": {"` + keyRef + `": "` + hex.EncodeToString([]byte(strings.Repeat("r", 32))) + `"}}`,
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir, []string{"-listen", "127.0.0.1:0", "-database-url-file", filepath.Join(dir, "db"),
		"-erase-database-url-file", filepath.Join(dir, "erase"), "-erase-login", testlib.Logins().Erase,
		"-cursor-key-file", filepath.Join(dir, "cursor"), "-keyring-file", filepath.Join(dir, "keyring"), "-key-ref", keyRef,
		"-web-dir", dist, "-web-headers-file", headersFile(t), "-blob-dir", t.TempDir()}
}

// listening reads the server's log until it says where it listens.
func listening(t *testing.T, lines *bufio.Scanner) string {
	t.Helper()
	for lines.Scan() {
		var line struct {
			Msg     string `json:"msg"`
			Address string `json:"address"`
		}
		if json.Unmarshal(lines.Bytes(), &line) == nil && line.Msg == "listening" {
			return line.Address
		}
		t.Log(lines.Text())
	}
	t.Fatalf("the server ended before it listened: %v", lines.Err())
	return ""
}

// served is the built server, running.
type served struct {
	t      *testing.T
	base   string
	client *httpclient.Client
	cmd    *exec.Cmd
	rest   chan error
}

// startBuilt starts the built server. The package proc runs a program to its end; the server runs until it is told to stop, so
// the test starts it itself, the program being the one it just built.
func startBuilt(t *testing.T, bin string, args []string) *served {
	t.Helper()
	cmd := &exec.Cmd{Path: bin, Args: append([]string{bin}, args...), Env: testlib.Env(testlib.Root(t))}
	logs, err := cmd.StderrPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			if stopErr := errors.Join(cmd.Process.Kill(), cmd.Wait()); stopErr != nil {
				t.Log(stopErr)
			}
		}
	})
	lines := bufio.NewScanner(logs)
	addr := listening(t, lines)
	rest := make(chan error, 1)
	go func() {
		for lines.Scan() {
			continue
		}
		rest <- lines.Err()
	}()
	client, err := httpclient.New(30*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
	if err != nil {
		t.Fatal(err)
	}
	return &served{t: t, base: "http://" + addr, client: client, cmd: cmd, rest: rest}
}

func (s *served) fetch(path string, header map[string]string) (int, http.Header, string) {
	s.t.Helper()
	req, err := http.NewRequestWithContext(s.t.Context(), http.MethodGet, s.base+path, nil)
	if err != nil {
		s.t.Fatal(err)
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	res, err := s.client.Do(s.t.Context(), req)
	if err != nil {
		s.t.Fatal(err)
	}
	body, err := io.ReadAll(res.Body)
	if err = errors.Join(err, res.Body.Close()); err != nil {
		s.t.Fatal(err)
	}
	return res.StatusCode, res.Header, string(body)
}

// stop tells the server to stop as an orchestrator does, and fails the test unless it stops cleanly.
func (s *served) stop() {
	s.t.Helper()
	if err := s.cmd.Process.Signal(syscall.SIGTERM); err != nil {
		s.t.Fatal(err)
	}
	if err := errors.Join(<-s.rest, s.cmd.Wait()); err != nil {
		s.t.Errorf("the server did not stop cleanly when told to: %v", err)
	}
}

func TestTheBuiltServerMigratesStartsAndServesTheApplicationAndTheAPI(t *testing.T) {
	root := testlib.Root(t)
	dist := webDist(t, root)
	bin := filepath.Join(t.TempDir(), "server")
	runStep(t, root, root, "go", "build", "-o", bin, "./cmd/server")
	owner := testlib.EmptyDatabaseURL(t)
	dir, args := e2eFiles(t, appURL(t, owner), owner, dist)
	l := testlib.Logins()
	if out := runStep(t, root, root, bin, "migrate", "-owner-database-url-file", filepath.Join(dir, "owner"),
		"-owner-login", l.Owner, "-app-login", l.App, "-read-login", l.Read, "-erase-login", l.Erase); !strings.Contains(out, "applied kernel/0001_") {
		t.Fatalf("migrate:\n%s", out)
	}
	s := startBuilt(t, bin, args)
	checkApplication(t, s)
	checkAPI(t, s)
	s.stop()
}

// checkApplication fetches the page and the hashed script it names, with exactly the headers of the file, and the fallback.
func checkApplication(t *testing.T, s *served) {
	t.Helper()
	code, h, page := s.fetch("/", map[string]string{"Accept": "text/html", "Accept-Encoding": "identity"})
	if code != http.StatusOK {
		t.Fatalf("the page: %d", code)
	}
	assertSpecHeaders(t, h, "index.html")
	asset := regexp.MustCompile(`/assets/[A-Za-z0-9_.-]+-[A-Za-z0-9_-]{8,}\.js`).FindString(page)
	if asset == "" {
		t.Fatalf("the page names no hashed script:\n%s", page)
	}
	code, h, _ = s.fetch(asset, nil)
	if code != http.StatusOK || h.Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("%s: %d %q", asset, code, h.Get("Content-Type"))
	}
	assertSpecHeaders(t, h, "assets/")
	if code, _, _ = s.fetch("/organizations/acme", map[string]string{"Sec-Fetch-Mode": "navigate"}); code != http.StatusOK {
		t.Errorf("a page of the application: %d", code)
	}
	if code, _, _ = s.fetch("/assets/missing-00000000.js", nil); code != http.StatusNotFound {
		t.Errorf("a missing asset: %d", code)
	}
}

// checkAPI fetches health, readiness and a public operation, with the API's own headers, even when asked as a page.
func checkAPI(t *testing.T, s *served) {
	t.Helper()
	for _, path := range []string{"/v1/health", "/v1/ready", "/v1/ping"} {
		code, h, _ := s.fetch(path, map[string]string{"Accept": "text/html", "Sec-Fetch-Mode": "navigate"})
		if code != http.StatusOK || !strings.HasPrefix(h.Get("Content-Type"), "application/json") ||
			h.Get("Content-Security-Policy") != "default-src 'none'; frame-ancestors 'none'" {
			t.Errorf("%s: %d %q %q", path, code, h.Get("Content-Type"), h.Get("Content-Security-Policy"))
		}
	}
	if code, _, _ := s.fetch("/v1/unknown", map[string]string{"Sec-Fetch-Mode": "navigate"}); code != http.StatusNotFound {
		t.Errorf("an unknown API path: %d", code)
	}
}
