package cli_test

import (
	"bytes"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
)

// secret is a token-shaped text made at run time, so no literal of one is in the source.
func secret(kind string) string { return "lw" + kind + "_" + strings.Repeat("Ab3Xy", 12) }

// fake is a server with the committed contract and a few operations. Each request it gets is kept.
type fake struct {
	t        *testing.T
	srv      *httptest.Server
	mu       sync.Mutex
	contract []byte
	etag     string
	token    string
	seen     []seen
	// answer, when set, answers the operations instead of the default.
	answer func(w http.ResponseWriter, r *http.Request)
}

type seen struct {
	method, path, query, auth, via, ua, key, inm string
	body                                         string
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{t: t, token: secret("s"), contract: committed(t)}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func committed(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("../../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := faces.Build(data)
	if err != nil {
		t.Fatal(err)
	}
	out, err := cat.Document().JSON()
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// edit changes a contract's text, and fails the test when the text it means to change is not there.
func edit(t *testing.T, contract []byte, old, replacement string) []byte {
	t.Helper()
	if !bytes.Contains(contract, []byte(old)) {
		t.Fatalf("the contract has no %q to change", old)
	}
	return bytes.ReplaceAll(contract, []byte(old), []byte(replacement))
}

func (f *fake) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	body, err := io.ReadAll(r.Body)
	if err != nil {
		f.t.Error(err)
	}
	f.seen = append(f.seen, seen{r.Method, r.URL.Path, r.URL.RawQuery, r.Header.Get("Authorization"), r.Header.Get("X-Launchway-Via"), r.Header.Get("User-Agent"), r.Header.Get("Idempotency-Key"), r.Header.Get("If-None-Match"), string(body)})
	contract, etag := f.contract, f.etag
	f.mu.Unlock()
	if r.URL.Path == "/v1/openapi.json" {
		if etag != "" {
			if r.Header.Get("If-None-Match") == etag {
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("ETag", etag)
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err = w.Write(contract); err != nil {
			f.t.Error(err)
		}
		return
	}
	if r.Header.Get("Authorization") != "Bearer "+f.token {
		f.problem(w, 401, "unauthenticated", "Sign in")
		return
	}
	if f.answer != nil {
		f.answer(w, r)
		return
	}
	switch {
	case r.URL.Path == "/v1/organizations/acme/whoami":
		f.reply(w, 200, `{"organization":{"id":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a5b","slug":"acme"},"principal":"0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60"}`)
	case r.URL.Path == "/v1/organizations/acme/git/repositories" && r.Method == "GET":
		f.reply(w, 200, `{"items":[{"id":"1","name":"payments","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x","updated_at":"y"}],"next_cursor":"more"}`)
	case r.URL.Path == "/v1/organizations/acme/git/repositories" && r.Method == "POST":
		f.reply(w, 201, `{"id":"2","name":"billing","visibility":"private","default_branch":"main","git_server":"s","archived":false,"created_at":"x","updated_at":"y"}`)
	default:
		f.problem(w, 404, "not_found", "Not found")
	}
}

func (f *fake) reply(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if _, err := io.WriteString(w, body); err != nil {
		f.t.Error(err)
	}
}

func (f *fake) problem(w http.ResponseWriter, status int, code, title string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	body := `{"type":"about:blank","title":"` + title + `","status":` + strconv.Itoa(status) + `,"code":"` + code + `","detail":"it\nfailed","request_id":"req-123"}`
	if _, err := io.WriteString(w, body); err != nil {
		f.t.Error(err)
	}
}

func (f *fake) requests() []seen {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]seen(nil), f.seen...)
}

// last is the last request that was not for the contract.
func (f *fake) last() seen {
	f.t.Helper()
	var out seen
	for _, s := range f.requests() {
		if s.path != "/v1/openapi.json" {
			out = s
		}
	}
	return out
}

// world is a run of the program in folders of its own.
type world struct {
	t             *testing.T
	config, cache string
	terminal      bool
	// person says standard input and standard error are terminals as well, so that a question is asked.
	person bool
	// lostIn and lostErr take one of the two terminals away from a person: input from a pipe, or error to a file.
	lostIn, lostErr bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{t: t, config: t.TempDir(), cache: t.TempDir()}
}

func (w *world) run(stdin string, args ...string) (code int, out, errOut string) {
	w.t.Helper()
	var o, e bytes.Buffer
	code = cli.Run(w.t.Context(), cli.Env{
		Stdin: strings.NewReader(stdin), Stdout: &o, Stderr: &e, ConfigDir: w.config, CacheDir: w.cache, Terminal: w.terminal, StdinTerminal: w.person && !w.lostIn, StderrTerminal: w.person && !w.lostErr, Version: "test",
	}, args)
	return code, o.String(), e.String()
}

// login signs the world in to the fake server and returns the token.
func (w *world) login(f *fake) {
	w.t.Helper()
	code, _, errOut := w.run(f.token+"\n", "auth", "login", "--server", f.srv.URL, "--org", "acme", "--token-stdin")
	if code != 0 {
		w.t.Fatalf("login: %d %s", code, errOut)
	}
}

// chmod changes the mode of a path; the modes the tests give are the ones the program must refuse.
func chmod(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func (w *world) credentials() string { return filepath.Join(w.config, "launchway", "credentials.json") }

func TestLoginKeepsTheTokenInAPrivateFileAndCommandsUseIt(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	info, err := os.Stat(w.credentials())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("the credentials file: %v %v", info, err)
	}
	dir, err := os.Stat(filepath.Dir(w.credentials()))
	if err != nil || dir.Mode().Perm() != 0o700 {
		t.Fatalf("the folder: %v %v", dir, err)
	}
}

func TestACommandSendsTheTokenAndTheFlagsAndNoViaHeader(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, errOut := w.run("", "git", "list-repositories", "--prefix", "pa", "--output", "json")
	if code != 0 || !strings.Contains(out, `"payments"`) {
		t.Fatalf("list: %d %q %q", code, out, errOut)
	}
	got := f.last()
	if got.auth != "Bearer "+f.token || got.via != "" || got.ua != "launchway-cli/test" || got.path != "/v1/organizations/acme/git/repositories" || got.query != "prefix=pa" {
		t.Errorf("the request was %+v", got)
	}
}

func TestStatusListsTheProfileAndLogoutForgetsIt(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, _ := w.run("", "auth", "status")
	if code != 0 || strings.Contains(out, f.token) || !strings.Contains(out, "Organization acme") || !strings.HasPrefix(out, "*") {
		t.Errorf("status: %d %q", code, out)
	}
	if code, _, _ = w.run("", "auth", "logout"); code != 0 {
		t.Fatalf("logout: %d", code)
	}
	if code, _, errOut := w.run("", "git", "list-repositories"); code != 2 || !strings.Contains(errOut, "not signed in") {
		t.Errorf("after logout: %d %q", code, errOut)
	}
}

func TestALoginWithAWrongTokenKeepsNothing(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	code, _, errOut := w.run(secret("p")+"\n", "auth", "login", "--server", f.srv.URL, "--org", "acme", "--token-stdin")
	if code != 1 || !strings.Contains(errOut, "unauthenticated") {
		t.Errorf("a wrong token: %d %q", code, errOut)
	}
	if _, err := os.Stat(w.credentials()); err == nil {
		t.Error("a token the server refused was kept")
	}
}

func TestSwitchChoosesTheProfile(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	if code, _, errOut := w.run(f.token, "auth", "login", "--server", f.srv.URL, "--org", "acme", "--profile", "second", "--token-stdin"); code != 0 {
		t.Fatalf("%d %s", code, errOut)
	}
	_, out, _ := w.run("", "auth", "status")
	if !strings.Contains(out, "* second") {
		t.Fatalf("status %q", out)
	}
	if code, _, _ := w.run("", "auth", "switch", "nope"); code != 2 {
		t.Errorf("an unknown profile: %d", code)
	}
	host := strings.TrimPrefix(f.srv.URL, "http://")
	if code, _, errOut := w.run("", "auth", "switch", host+"/acme"); code != 0 {
		t.Fatalf("switch: %d %s", code, errOut)
	}
	_, out, _ = w.run("", "auth", "status")
	if !strings.Contains(out, "* "+host+"/acme") {
		t.Errorf("status after switch %q", out)
	}
}

func TestATokenIsNeverAcceptedAsAnArgument(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	for _, args := range [][]string{
		{"git", "list-repositories", "--prefix", f.token},
		{"git", "get-repository", secret("p")},
		{"auth", "login", "--server", f.srv.URL, "--org", "acme", "--token", secret("p")},
		{"git", "list-repositories", "--prefix=" + secret("s")},
	} {
		before := len(f.requests())
		code, out, errOut := w.run("", args...)
		if code != 2 || strings.Contains(out+errOut, "Ab3Xy") || len(f.requests()) != before {
			t.Errorf("%v: code %d, output %q, requests %d", args[:2], code, out+errOut, len(f.requests())-before)
		}
	}
	// Without --token-stdin a login refuses to guess where the token is.
	if code, _, errOut := w.run(f.token, "auth", "login", "--server", f.srv.URL, "--org", "acme"); code != 2 || strings.Contains(errOut, f.token) {
		t.Errorf("login with no --token-stdin: %d %q", code, errOut)
	}
}

func TestTheCredentialsFileMustBePrivate(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	for name, mod := range map[string]func(){
		"a file open to the group":   func() { chmod(t, w.credentials(), 0o640) },
		"a file open to others":      func() { chmod(t, w.credentials(), 0o604) },
		"a folder open to the group": func() { chmod(t, filepath.Dir(w.credentials()), 0o750) },
	} {
		mod()
		before := len(f.requests())
		code, out, errOut := w.run("", "git", "list-repositories")
		if code != 2 || !strings.Contains(errOut, "open to the group or to others") || strings.Contains(out+errOut, f.token) || len(f.requests()) != before {
			t.Errorf("%s: code %d %q requests %d", name, code, errOut, len(f.requests())-before)
		}
		if code, _, _ = w.run("", "auth", "status"); code != 2 {
			t.Errorf("%s: status read it (%d)", name, code)
		}
		chmod(t, w.credentials(), 0o600)
		chmod(t, filepath.Dir(w.credentials()), 0o700)
	}
	if code, _, errOut := w.run("", "git", "list-repositories"); code != 0 {
		t.Errorf("a private file was refused: %d %q", code, errOut)
	}
}

func TestATokenFileMustBePrivateToo(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	file := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(file, []byte(f.token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := func(path string) []string {
		return []string{"git", "list-repositories", "--token-file", path, "--server", f.srv.URL, "--org", "acme"}
	}
	code, out, errOut := w.run("", args(file)...)
	if code != 0 || !strings.Contains(out, "payments") {
		t.Fatalf("a token file: %d %q %q", code, out, errOut)
	}
	chmod(t, file, 0o644)
	if code, _, errOut = w.run("", args(file)...); code != 2 || strings.Contains(errOut, f.token) {
		t.Errorf("an open token file: %d %q", code, errOut)
	}
}

// A Kubernetes Secret volume holds a file as a link into a folder the kubelet swaps, with mode 0644 unless defaultMode says otherwise:
// a link to a plain file that only its owner can write is accepted. A file that others can write, a link to one, a link that leads
// nowhere and a link to a folder are not.
func TestATokenFileMayBeALinkToAFileOthersCannotWrite(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	dir := t.TempDir()
	target := filepath.Join(dir, "..data-file")
	if err := os.WriteFile(target, []byte(f.token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "token")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, "dangling")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "folder")); err != nil {
		t.Fatal(err)
	}
	run := func(path string) (int, string) {
		code, _, errOut := w.run("", "git", "list-repositories", "--token-file", path, "--server", f.srv.URL, "--org", "acme")
		return code, errOut
	}
	for _, mode := range []fs.FileMode{0o600, 0o644, 0o444} {
		chmod(t, target, mode)
		if code, errOut := run(link); code != 0 {
			t.Errorf("a link to a file of mode %o: %d %q", mode, code, errOut)
		}
	}
	for _, mode := range []fs.FileMode{0o664, 0o646, 0o666} {
		chmod(t, target, mode)
		if code, errOut := run(link); code != 2 || strings.Contains(errOut, f.token) {
			t.Errorf("a link to a file of mode %o: %d %q", mode, code, errOut)
		}
	}
	for _, name := range []string{"dangling", "folder"} {
		if code, _ := run(filepath.Join(dir, name)); code != 2 {
			t.Errorf("the link %s: %d", name, code)
		}
	}
}

func TestASymlinkedCredentialsFileIsRefused(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	moved := filepath.Join(t.TempDir(), "elsewhere.json")
	if err := os.Rename(w.credentials(), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(moved, w.credentials()); err != nil {
		t.Fatal(err)
	}
	before := len(f.requests())
	code, _, errOut := w.run("", "git", "list-repositories")
	if code != 2 || !strings.Contains(errOut, "not a plain file") || len(f.requests()) != before {
		t.Errorf("a credentials file that is a link: %d %q", code, errOut)
	}
}

func TestACredentialsFolderThatOthersCanWriteToIsRefused(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	chmod(t, w.config, 0o777)
	defer chmod(t, w.config, 0o700)
	before := len(f.requests())
	code, _, errOut := w.run("", "git", "list-repositories")
	if code != 2 || !strings.Contains(errOut, "written to by the group or by others") || len(f.requests()) != before {
		t.Errorf("a configuration folder open for writing: %d %q", code, errOut)
	}
	if code, _, _ = w.run(f.token, "auth", "login", "--server", f.srv.URL, "--org", "acme", "--token-stdin"); code != 2 {
		t.Errorf("login kept a token in it: %d", code)
	}
}

func TestAProfileTokenIsNeverSentToAnotherServer(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	other := newFake(t)
	before := len(other.requests())
	if code, _, _ := w.run("", "git", "list-repositories", "--server", other.srv.URL); code != 2 || len(other.requests()) != before {
		t.Errorf("--server beside a saved profile: %d", code)
	}
}

func TestPlainHTTPIsRefusedExceptOnLoopback(t *testing.T) {
	w := newWorld(t)
	for _, server := range []string{"http://launchway.example.com", "http://10.1.2.3:8080", "http://[2001:db8::1]"} {
		code, _, errOut := w.run(secret("s"), "auth", "login", "--server", server, "--org", "acme", "--token-stdin")
		if code != 2 || !strings.Contains(errOut, "plain http") {
			t.Errorf("%s: %d %q", server, code, errOut)
		}
	}
	// Loopback is allowed: the fake is on 127.0.0.1, and login reaches it.
	f := newFake(t)
	if !strings.HasPrefix(f.srv.URL, "http://127.0.0.1") {
		t.Fatalf("the test server is at %s", f.srv.URL)
	}
	if code, _, errOut := w.run(f.token, "auth", "login", "--server", f.srv.URL, "--org", "acme", "--token-stdin"); code != 0 {
		t.Errorf("loopback: %d %q", code, errOut)
	}
	// --allow-http lets the other address through to the network (which here is refused: no such server answers).
	code, _, errOut := w.run(secret("s"), "auth", "login", "--server", "http://127.0.0.2:1", "--org", "acme", "--token-stdin", "--allow-http")
	if code != 3 || strings.Contains(errOut, "plain http") {
		t.Errorf("--allow-http: %d %q", code, errOut)
	}
	for _, bad := range []string{"", "ftp://x", "https://user:pw@x", "https://x/path", "https://x?q=1", "notaurl"} {
		if code, _, _ = w.run(secret("s"), "auth", "login", "--server", bad, "--org", "acme", "--token-stdin"); code != 2 {
			t.Errorf("%q: %d", bad, code)
		}
	}
}

func TestANewerServerContractAddsCommandsWithoutARebuild(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	if code, _, errOut := w.run("", "git", "list-trash"); code != 4 {
		t.Fatalf("the committed contract's own command was not answered: %d %q", code, errOut)
	}
	if code, _, errOut := w.run("", "git", "list-repos-newer"); code != 2 || !strings.Contains(errOut, "no such command") {
		t.Fatalf("a command the contract lacks: %d %q", code, errOut)
	}
	// The server is upgraded: one operation of its contract now has another id.
	f.mu.Lock()
	f.contract = edit(t, f.contract, `"operationId": "gitListTrash"`, `"operationId": "gitListRepositoriesNewer"`)
	f.mu.Unlock()
	code, out, errOut := w.run("", "git", "list-repositories-newer")
	if code != 4 || out != "" {
		t.Fatalf("a command of the newer contract: %d %q %q", code, out, errOut)
	}
	if got := f.last(); got.path != "/v1/organizations/acme/git/trash" {
		t.Errorf("the new command went to %q", got.path)
	}
	if code, _, _ = w.run("", "git", "list-trash"); code != 2 {
		t.Errorf("a command the newer contract dropped is still there (%d)", code)
	}
}

func TestTheSavedContractIsUsedWhenTheServerIsGone(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	if code, _, _ := w.run("", "git", "list-repositories"); code != 0 {
		t.Fatal(code)
	}
	f.srv.Close()
	code, _, errOut := w.run("", "git", "list-repositories")
	if code != 3 || !strings.Contains(errOut, "contract saved earlier") || !strings.Contains(errOut, "request failed") {
		t.Errorf("with the server gone: %d %q", code, errOut)
	}
	empty := newWorld(t)
	empty.config = w.config
	if code, _, errOut = empty.run("", "git", "list-repositories"); code != 3 {
		t.Errorf("no saved contract: %d %q", code, errOut)
	}
}

func TestAMalformedContractStopsTheCLI(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	for name, text := range map[string]string{
		"not JSON":     "{{{",
		"no paths":     `{"openapi":"3.1.0"}`,
		"fails a lint": string(edit(t, f.contract, `"summary": "List the repositories of an Organization"`, `"summary": ""`)),
	} {
		f.mu.Lock()
		f.contract = []byte(text)
		f.mu.Unlock()
		before := len(f.requests())
		code, out, errOut := w.run("", "git", "list-repositories")
		if code != 3 || out != "" || !strings.Contains(errOut, "contract cannot be used") {
			t.Errorf("%s: %d %q %q", name, code, out, errOut)
		}
		for _, s := range f.requests()[before:] {
			if s.path != "/v1/openapi.json" {
				t.Errorf("%s: a command ran from a contract that did not pass: %s", name, s.path)
			}
		}
	}
}

func TestAContractWithAnETagIsAskedForByIt(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	f.etag = `"v1"`
	w.login(f)
	if code, _, _ := w.run("", "git", "list-repositories"); code != 0 {
		t.Fatal(code)
	}
	code, out, errOut := w.run("", "git", "list-repositories", "-o", "json")
	if code != 0 || !strings.Contains(out, "payments") {
		t.Fatalf("after a 304: %d %q %q", code, out, errOut)
	}
	var asked []string
	for _, s := range f.requests() {
		if s.path == "/v1/openapi.json" {
			asked = append(asked, s.inm)
		}
	}
	if len(asked) < 2 || asked[0] != "" || asked[len(asked)-1] != `"v1"` {
		t.Errorf("the contract was asked for with If-None-Match values %q", asked)
	}
	for _, s := range f.requests() {
		if s.path == "/v1/openapi.json" && s.auth != "" {
			t.Errorf("the public contract was asked for with a credential")
		}
	}
}

func TestErrorsPrintTheCodeAndRequestID(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, errOut := w.run("", "git", "get-repository", "missing")
	if code != 4 || out != "" {
		t.Fatalf("not found: %d %q", code, out)
	}
	for _, want := range []string{"Not found", "code=not_found", "request_id=req-123"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("%q is not in %q", want, errOut)
		}
	}
	if strings.ContainsAny(strings.TrimSuffix(errOut, "\n"), "\n\x1b") {
		t.Errorf("a control character of the server's text reached the terminal: %q", errOut)
	}
	f.token = secret("p") // the saved token is now wrong
	code, _, errOut = w.run("", "git", "list-repositories")
	if code != 1 || !strings.Contains(errOut, "code=unauthenticated") || !strings.Contains(errOut, "expired or been revoked") {
		t.Errorf("unauthenticated: %d %q", code, errOut)
	}
	f.token = secret("s")
	f.answer = func(w http.ResponseWriter, _ *http.Request) { f.problem(w, 503, "unavailable", "Unavailable") }
	if code, _, _ = w.run("", "git", "list-repositories"); code != 3 {
		t.Errorf("a server failure: %d", code)
	}
	f.answer = func(w http.ResponseWriter, _ *http.Request) { f.reply(w, 409, "not json") }
	if code, _, errOut = w.run("", "git", "list-repositories"); code != 1 || !strings.Contains(errOut, "Conflict") {
		t.Errorf("a refusal with no problem document: %d %q", code, errOut)
	}
}

func TestNoTokenInDebugOutput(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, errOut := w.run("", "git", "list-repositories", "--debug")
	if code != 0 {
		t.Fatal(code, errOut)
	}
	if !strings.Contains(errOut, "request") || !strings.Contains(errOut, "/v1/organizations/acme/git/repositories") || !strings.Contains(errOut, "[redacted]") {
		t.Errorf("the debug lines: %q", errOut)
	}
	if strings.Contains(errOut+out, f.token) || strings.Contains(errOut+out, "Ab3Xy") {
		t.Errorf("a token is in the output: %q", errOut)
	}
	code, _, errOut = w.run(f.token, "auth", "login", "--server", f.srv.URL, "--org", "acme", "--token-stdin", "--debug")
	if code != 0 || strings.Contains(errOut, "Ab3Xy") {
		t.Errorf("login debug: %d %q", code, errOut)
	}
}

func TestAnAnswerThatHoldsATokenIsPrintedWithItHidden(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	f.answer = func(w http.ResponseWriter, _ *http.Request) {
		f.reply(w, 200, `{"items":[{"id":"`+secret("p")+`","name":"x","visibility":"private","default_branch":"main","git_server":"s","archived":false}]}`)
	}
	for _, format := range []string{"json", "table", "yaml"} {
		code, out, _ := w.run("", "git", "list-repositories", "-o", format)
		if code != 0 || strings.Contains(out, "Ab3Xy") || !strings.Contains(out, "[redacted]") {
			t.Errorf("%s: %d %q", format, code, out)
		}
	}
}

func TestOutputFormatsAndColumns(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, errOut := w.run("", "git", "list-repositories", "--output", "table")
	if code != 0 || !strings.HasPrefix(out, "ID") || !strings.Contains(out, "payments") || strings.Contains(out, "next_cursor") {
		t.Fatalf("table: %d %q", code, out)
	}
	if !strings.Contains(errOut, "--cursor") || !strings.Contains(errOut, "more") {
		t.Errorf("no note of the next page: %q", errOut)
	}
	code, out, _ = w.run("", "git", "list-repositories", "-o", "table", "--columns", "name,created_at")
	if code != 0 || !strings.HasPrefix(out, "NAME") || !strings.Contains(out, "CREATED AT") {
		t.Errorf("columns: %d %q", code, out)
	}
	if code, _, _ = w.run("", "git", "list-repositories", "-o", "table", "--columns", "nothing"); code != 2 {
		t.Errorf("an unknown column: %d", code)
	}
}

func TestYAMLAndTheDefaultOutput(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, _ := w.run("", "git", "list-repositories", "-o", "yaml")
	if code != 0 || !strings.HasPrefix(out, "items:\n") || !strings.Contains(out, "next_cursor: more") {
		t.Errorf("yaml: %d %q", code, out)
	}
	if code, _, _ = w.run("", "git", "list-repositories", "-o", "xml"); code != 2 {
		t.Errorf("an unknown format: %d", code)
	}
	// Terminal or not decides the default.
	_, out, _ = w.run("", "git", "list-repositories")
	if !strings.HasPrefix(out, `{"items"`) {
		t.Errorf("not a terminal: %q", out)
	}
	w.terminal = true
	_, out, _ = w.run("", "git", "list-repositories")
	if !strings.HasPrefix(out, "ID") {
		t.Errorf("a terminal: %q", out)
	}
}

func TestACreateSendsTheBodyAndAKey(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, errOut := w.run("", "git", "create-repository", "--yes", "--name", "billing", "--visibility", "private", "--idempotency-key", "retry-key-1")
	if code != 0 || !strings.Contains(out, `"billing"`) {
		t.Fatalf("%d %q %q", code, out, errOut)
	}
	got := f.last()
	if got.method != "POST" || got.body != `{"name":"billing","visibility":"private"}` || got.key != "retry-key-1" {
		t.Errorf("the request was %+v", got)
	}
	file := filepath.Join(t.TempDir(), "body.json")
	if err := os.WriteFile(file, []byte(`{"name":"x","default_branch":"trunk"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut = w.run("", "git", "create-repository", "--yes", "--body", file, "--visibility", "private"); code != 0 {
		t.Fatal(code, errOut)
	}
	if got = f.last(); got.body != `{"default_branch":"trunk","name":"x","visibility":"private"}` {
		t.Errorf("body %q", got.body)
	}
	if code, _, _ = w.run(`{"name":"fromstdin"}`, "git", "create-repository", "--yes", "--body", "-"); code != 0 || f.last().body != `{"name":"fromstdin"}` {
		t.Errorf("stdin body: %d %q", code, f.last().body)
	}
	if code, _, errOut = w.run("", "git", "create-repository"); code != 2 || !strings.Contains(errOut, "needs a body") {
		t.Errorf("no body: %d %q", code, errOut)
	}
	if code, _, _ = w.run("", "git", "create-repository", "--name", "x", "--visibility", "secret"); code != 2 {
		t.Errorf("a bad enum: %d", code)
	}
	if code, _, _ = w.run("", "git", "create-repository", "--nope", "x"); code != 2 {
		t.Errorf("an unknown flag: %d", code)
	}
}

func TestHelpComesFromTheContract(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, _ := w.run("", "git", "create-repository", "--help")
	if code != 0 || !strings.Contains(out, "Make a repository") || !strings.Contains(out, "--visibility string (one of private)") || !strings.Contains(out, "Example body") {
		t.Errorf("command help: %d %q", code, out)
	}
}

func TestHelpOfAreasAndOfTheProgram(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	code, out, _ := w.run("", "git")
	if code != 0 || !strings.Contains(out, "create-repository") || !strings.Contains(out, "list-repositories") {
		t.Errorf("area help: %d %q", code, out)
	}
	if code, _, _ = w.run("", "nothing"); code != 2 {
		t.Errorf("an unknown area: %d", code)
	}
	code, out, _ = w.run("", "help")
	if code != 0 || !strings.Contains(out, "Areas of the server you are signed in to:") {
		t.Errorf("top help: %d %q", code, out)
	}
	out2 := newWorld(t)
	if code, out, _ = out2.run("", "help"); code != 0 || !strings.Contains(out, "Usage:") || strings.Contains(out, "Areas of the server") {
		t.Errorf("help when signed out: %d %q", code, out)
	}
	if code, out, _ = out2.run("", "version"); code != 0 || out != "launchway test\n" {
		t.Errorf("version: %d %q", code, out)
	}
}

func TestARequiredIdempotencyKeyIsMadeAndShown(t *testing.T) {
	f := newFake(t)
	f.contract = edit(t, f.contract, `"x-launchway-idempotency": "optional"`, `"x-launchway-idempotency": "required"`)
	w := newWorld(t)
	w.login(f)
	code, _, errOut := w.run("", "git", "create-repository", "--yes", "--name", "billing")
	if code != 0 {
		t.Fatalf("%d %q", code, errOut)
	}
	key := f.last().key
	if len(key) != 32 || !strings.Contains(errOut, "--idempotency-key="+key) {
		t.Errorf("key %q, message %q", key, errOut)
	}
}

func TestAYesOrNoFlagTakesTrueOrFalseOrNothing(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	for args, want := range map[string]string{"--archived true": `{"archived":true}`, "--archived": `{"archived":true}`, "--archived false": `{"archived":false}`, "--archived=false": `{"archived":false}`} {
		argv := append([]string{"git", "update-repository", "payments", "--yes", "--if-match", "*"}, strings.Fields(args)...)
		w.run("", argv...)
		if got := f.last(); got.body != want || got.method != "PATCH" || got.path != "/v1/organizations/acme/git/repositories/payments" {
			t.Errorf("%s: sent %s %s %s, want %s", args, got.method, got.path, got.body, want)
		}
	}
	if code, _, _ := w.run("", "git", "update-repository", "payments", "--yes", "--if-match", "*", "--archived=maybe"); code != 2 {
		t.Errorf("a yes-or-no flag with another value: %d", code)
	}
}

// A redirect is never followed: the token would go with it to another port of the same host, which is not the server.
func TestNoRedirectIsFollowed(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	other := newFake(t)
	f.answer = func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", other.srv.URL+"/v1/organizations/acme/git/repositories")
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	code, out, errOut := w.run("", "git", "list-repositories")
	if code != 3 || out != "" || len(other.requests()) != 0 {
		t.Errorf("a redirect: %d %q %q, and the other server saw %d requests", code, out, errOut, len(other.requests()))
	}
}

// Text from the contract or from an answer cannot move the cursor, clear the screen or turn a line around: ESC, the C1 controls (U+009B
// is a one-character escape), DEL and the bidirectional overrides are never written as they are.
func TestEscapesFromTheContractAndFromAnswersNeverReachTheTerminal(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	dirty := "\\u001b[2J\\u009b31m\\u007f\\u202e"
	f.contract = edit(t, f.contract, `"summary": "Make a repository"`, `"summary": "Make `+dirty+` a repository"`)
	f.contract = edit(t, f.contract, `"description": "The most repositories a page holds."`, `"description": "The most `+dirty+` a page holds."`)
	// A repository is made private only, so "private" is the one value of the flag; it is changed wherever the contract names it, in the
	// examples too, which must fit the schema.
	f.contract = edit(t, f.contract, `"private"`, `"priv`+dirty+`ate"`)
	for _, args := range [][]string{{"git", "create-repository", "--help"}, {"git"}, {"git", "list-repositories", "--help"}, {"help"}} {
		code, out, errOut := w.run("", args...)
		if code != 0 || (strings.Contains(strings.Join(args, " "), "create-repository") && !strings.Contains(out, "Make")) {
			t.Fatalf("%v: %d %q %q", args, code, out, errOut)
		}
		assertClean(t, args[0]+" "+args[len(args)-1], out+errOut)
	}
	f.answer = func(w http.ResponseWriter, _ *http.Request) {
		f.reply(w, 200, "{\"items\":[{\"id\":\"1\",\"name\":\"pay\u009bments\u202e\",\"visibility\":\"private\",\"default_branch\":\"main\",\"git_server\":\"s\",\"archived\":false}]}\r\n")
	}
	for _, format := range []string{"json", "table", "yaml"} {
		code, out, errOut := w.run("", "git", "list-repositories", "-o", format)
		if code != 0 {
			t.Fatalf("%s: %d %q", format, code, errOut)
		}
		assertClean(t, format, out+errOut)
		if format == "json" && !strings.Contains(out, `pay\u009bments\u202e`) {
			t.Errorf("the JSON answer does not keep the characters as escapes: %q", out)
		}
	}
	f.answer = func(w http.ResponseWriter, _ *http.Request) {
		f.problem(w, 404, "not_found", "Not\\u001b[2J\\u009b found")
	}
	code, _, errOut := w.run("", "git", "get-repository", "x")
	if code != 4 {
		t.Fatal(code, errOut)
	}
	assertClean(t, "a problem", errOut)
}

// assertClean fails when the text holds a character that is unsafe to print, other than the line end and the tab.
func assertClean(t *testing.T, where, text string) {
	t.Helper()
	for _, r := range text {
		if r == '\n' || r == '\t' {
			continue
		}
		if r < ' ' || r == 0x7f || (r >= 0x80 && r <= 0x9f) || r == 0x202e || r == 0x200e || r == 0x2066 {
			t.Errorf("%s: the output holds U+%04X in %q", where, r, text)
			return
		}
	}
}

// A value that equals a literal segment of another route would make the request that route's (pipelines/trash is the list of the
// trash, not the pipeline called trash): the command refuses it before anything is sent.
func TestAnArgumentThatIsALiteralSegmentOfAnotherRouteSendsNothing(t *testing.T) {
	f, w := newFake(t), newWorld(t)
	w.login(f)
	cat, err := faces.Build(committed(t))
	if err != nil {
		t.Fatal(err)
	}
	var area, verb string
	for _, c := range cat.Commands {
		if c.Operation.ID == "pipelinesGetPipeline" {
			area, verb = c.Area, c.Verb
		}
	}
	if verb == "" {
		t.Fatal("no command for pipelinesGetPipeline")
	}
	operations := func() (n int) {
		for _, r := range f.requests() {
			if r.path != "/v1/openapi.json" {
				n++
			}
		}
		return n
	}
	before := operations()
	code, _, errOut := w.run("", area, verb, "trash", "--output", "json")
	if code != 2 || !strings.Contains(errOut, "another command's route") || operations() != before {
		t.Errorf("exit %d, %d requests sent, error %q", code, operations()-before, errOut)
	}
}
