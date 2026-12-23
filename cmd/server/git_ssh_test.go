package main

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitssh"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// pushDenied is an Authorizer that lets every caller do everything but push while it is set, as a role without git.push would.
type pushDenied struct{ denied *atomic.Bool }

func (p pushDenied) Authorize(_ context.Context, req api.AuthzRequest) error {
	if p.denied.Load() && req.Permission == "git.push" {
		return api.ErrDenied
	}
	return nil
}

func (p pushDenied) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return p.Authorize(ctx, req)
}

// sshWorld is a real server with the Git transport and Git over SSH, one Organization acme with its first Owner, and a key of the Owner.
type sshWorld struct {
	t       *testing.T
	r       *running
	cookies map[string]string
	address string
	home    string
	keyFile string
	known   string
	hostKey ssh.PublicKey
	denied  *atomic.Bool
	binary  string
	// overHTTP is the address of the Git transport over HTTP.
	overHTTP string
	// sshBinary is the OpenSSH client.
	sshBinary string
}

// ownerKey writes an ed25519 private key for the OpenSSH client and returns its path and the public key line.
func ownerKey(t *testing.T, dir, name string) (string, string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, name)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err = os.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	key, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	return path, strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key)))
}

func startSSHWorld(t *testing.T) *sshWorld {
	t.Helper()
	denied := new(atomic.Bool)
	return startSSHWorldWith(t, denied, pushDenied{denied: denied})
}

// startSSHWorldWith is startSSHWorld with the Authorizer given: nil is the identity part's own.
func startSSHWorldWith(t *testing.T, denied *atomic.Bool, authorizer api.UnitAuthorizer) *sshWorld {
	t.Helper()
	return startSSHWorldRunning(t, denied, authorizer, gitRunner{clk: gitDoorClock{}})
}

// startSSHWorldRunning is startSSHWorldWith with what runs Git for the server.
func startSSHWorldRunning(t *testing.T, denied *atomic.Bool, authorizer api.UnitAuthorizer, runner role.Runner) *sshWorld {
	t.Helper()
	w := &sshWorld{t: t, cookies: map[string]string{}, denied: denied, binary: testlib.NeedTool(t, "git")}
	w.sshBinary = testlib.NeedTool(t, "ssh")
	w.home = t.TempDir()
	hostFile := filepath.Join(w.home, "host_key")
	w.address, w.overHTTP = freeAddress(t), freeAddress(t)
	ctx, stop := context.WithCancel(t.Context())
	s := newSetup(t)
	s.args = append(s.args, "-git-listen", w.overHTTP, "-git-root", privateRoot(t), "-git-binary", w.binary,
		"-git-ssh-listen", w.address, "-git-ssh-host-key-file", hostFile, "-git-ssh-generate-host-key")
	w.r = launchLogging(ctx, t, s, wiring{clock: gitDoorClock{}, gitRunner: runner, authorizer: authorizer}, stop, testLog{t})
	t.Cleanup(func() {
		w.r.stop()
		<-w.r.done
	})
	signers, err := gitssh.LoadHostKeys(hostFile, false)
	if err != nil {
		t.Fatal(err)
	}
	host, port, _ := strings.Cut(w.address, ":")
	w.known = filepath.Join(w.home, "known_hosts")
	w.hostKey = signers[0].PublicKey()
	line := "[" + host + "]:" + port + " " + string(ssh.MarshalAuthorizedKey(signers[0].PublicKey()))
	if err = os.WriteFile(w.known, []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	var pub string
	w.keyFile, pub = ownerKey(t, w.home, "id_ed25519")
	w.makeOwner(s)
	w.addKey(pub)
	return w
}

// browseWith is browse with more headers.
func (w *sshWorld) call(method, path string, body any, headers ...string) (int, []byte) {
	w.t.Helper()
	status, text, _ := w.callFull(method, path, body, headers...)
	return status, text
}

// callFull is call with the answer's headers.
func (w *sshWorld) callFull(method, path string, body any, headers ...string) (int, []byte, http.Header) {
	w.t.Helper()
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			w.t.Fatal(err)
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(w.t.Context(), method, w.r.base+path, rd)
	if err != nil {
		w.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet {
		req.Header.Set("Origin", publicOrigin)
		req.Header.Set(access.CSRFHeader, "1")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	for name, value := range w.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	res, err := w.r.client.Do(w.t.Context(), req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			w.t.Error(cerr)
		}
	}()
	text, err := io.ReadAll(res.Body)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, c := range res.Cookies() {
		if c.MaxAge < 0 || c.Value == "" {
			delete(w.cookies, c.Name)
		} else {
			w.cookies[c.Name] = c.Value
		}
	}
	return res.StatusCode, text, res.Header
}

// makeOwner makes the Organization acme and its first Owner, signed in with a passkey, who has just proven it.
func (w *sshWorld) makeOwner(s setup) {
	w.t.Helper()
	operator := map[string]string{}
	w.r.registerWith(operator, hostCodeOf(w.t, s))
	status, body := w.r.browse(operator, "POST", "/v1/operator/organizations", map[string]string{"slug": "acme", "name": "Acme", "key": "create-acme-1"})
	var created struct {
		Invitation struct {
			Link string `json:"link"`
		} `json:"invitation"`
	}
	if err := json.Unmarshal(body, &created); status != 201 || err != nil {
		w.t.Fatalf("create: %d %s", status, body)
	}
	_, text, _ := strings.Cut(created.Invitation.Link, "#")
	status, body = w.call("POST", "/v1/access/invitations/start", map[string]string{"invitation": text})
	var o access.CreationOptions
	if err := json.Unmarshal(body, &o); status != 200 || err != nil {
		w.t.Fatalf("start: %d %s", status, body)
	}
	handle, err := base64.RawURLEncoding.DecodeString(o.User.ID)
	if err != nil {
		w.t.Fatal(err)
	}
	auth := webauthntest.New(publicOrigin, "launchway.test")
	passkey, reg, err := auth.Register(o.Challenge, handle)
	if err != nil {
		w.t.Fatal(err)
	}
	if status, body = w.call("POST", "/v1/access/invitations/finish", map[string]any{"credential": reg}); status != 204 {
		w.t.Fatalf("finish: %d %s", status, body)
	}
	status, body = w.call("POST", "/v1/access/member/step-up/start", map[string]any{})
	var st access.StartedRequest
	if err = json.Unmarshal(body, &st); status != 200 || err != nil {
		w.t.Fatalf("start the step-up: %d %s", status, body)
	}
	as, err := auth.Assert(st.Options.Challenge, passkey)
	if err != nil {
		w.t.Fatal(err)
	}
	if status, body = w.call("POST", "/v1/access/member/step-up/finish", map[string]any{"ceremony": st.Ceremony, "credential": as}); status != 204 {
		w.t.Fatalf("finish the step-up: %d %s", status, body)
	}
}

// addKey registers the public key as the Owner's, by the API.
func (w *sshWorld) addKey(line string) {
	w.t.Helper()
	status, body := w.call("POST", "/v1/access/member/ssh-keys", map[string]string{"name": "test laptop", "public_key": line})
	if status != 201 {
		w.t.Fatalf("add the key: %d %s", status, body)
	}
}

// git runs Git with the OpenSSH client set to the world's key and known hosts, in dir, and returns what it wrote.
func (w *sshWorld) git(dir, keyFile string, args ...string) (string, error) {
	w.t.Helper()
	return w.gitIn(w.t.Context(), dir, keyFile, args...)
}

func (w *sshWorld) gitIn(ctx context.Context, dir, keyFile string, args ...string) (string, error) {
	w.t.Helper()
	cmd := exec.CommandContext(ctx, "/bin/true")
	cmd.Path, cmd.Args = w.binary, append([]string{w.binary, "-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "init.defaultBranch=main"}, args...)
	cmd.Dir = dir
	cmd.Env = append(testlib.Env(testlib.Root(w.t)), "HOME="+w.home, "GIT_SSH_COMMAND="+w.sshCommand(keyFile))
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (w *sshWorld) sshCommand(keyFile string) string {
	_, port, _ := strings.Cut(w.address, ":")
	return "ssh -i " + keyFile + " -o IdentitiesOnly=yes -o IdentityAgent=none -o BatchMode=yes -o StrictHostKeyChecking=yes -o UserKnownHostsFile=" + w.known + " -o GlobalKnownHostsFile=/dev/null -o ConnectTimeout=10 -p " + port
}

func (w *sshWorld) url(path string) string {
	host, port, _ := strings.Cut(w.address, ":")
	return "ssh://git@" + host + ":" + port + "/" + path
}

// ssh runs the OpenSSH client against the listener.
func (w *sshWorld) ssh(keyFile string, args ...string) (string, error) {
	w.t.Helper()
	host, port, _ := strings.Cut(w.address, ":")
	all := []string{"-i", keyFile, "-o", "IdentitiesOnly=yes", "-o", "IdentityAgent=none", "-o", "BatchMode=yes", "-o", "StrictHostKeyChecking=yes",
		"-o", "UserKnownHostsFile=" + w.known, "-o", "GlobalKnownHostsFile=/dev/null", "-o", "ConnectTimeout=10", "-p", port}
	cmd := exec.CommandContext(w.t.Context(), "/bin/true")
	cmd.Path, cmd.Args = w.sshBinary, append([]string{w.sshBinary}, append(all, append([]string{"git@" + host}, args...)...)...)
	cmd.Env = append(testlib.Env(testlib.Root(w.t)), "HOME="+w.home)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// waitRepository makes the repository payments by the API and waits until its directory exists on the server.
func (w *sshWorld) waitRepository() {
	w.t.Helper()
	status, body := w.call("POST", "/v1/organizations/acme/git/repositories", map[string]string{"name": "payments"}, "Idempotency-Key", "make-payments")
	if status != 201 {
		w.t.Fatalf("make the repository: %d %s", status, body)
	}
	probe, found := context.WithTimeout(w.t.Context(), 30*time.Second)
	defer found()
	var last error
	err := wait.Every(probe, 200*time.Millisecond, func(ctx context.Context) {
		if _, last = w.gitIn(ctx, w.home, w.keyFile, "ls-remote", w.url("acme/payments.git")); last == nil {
			found()
		}
	})
	if last != nil {
		w.t.Fatalf("the repository never appeared on disk: %v (%v)", last, err)
	}
}

// A person adds a key through the API, then clones, pushes and clones again over real SSH, with the host key checked against a known
// hosts file; the pushed commit is the one cloned.
func TestARealCloneAndPushOverSSHWithARegisteredKey(t *testing.T) {
	w := startSSHWorld(t)
	w.waitRepository()
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "first"}} {
		if out, err := w.git(dir, w.keyFile, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte("hello over ssh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "README"}, {"commit", "-m", "readme"}, {"push", w.url("acme/payments.git"), "HEAD:refs/heads/main"}} {
		if out, err := w.git(dir, w.keyFile, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	copyDir := filepath.Join(t.TempDir(), "copy")
	if out, err := w.git(t.TempDir(), w.keyFile, "clone", w.url("acme/payments.git"), copyDir); err != nil {
		t.Fatalf("clone: %v\n%s", err, out)
	}
	got, err := os.ReadFile(filepath.Clean(filepath.Join(copyDir, "README")))
	if err != nil || string(got) != "hello over ssh\n" {
		t.Fatalf("the clone holds %q (%v)", got, err)
	}
	// The key shows in the list with its fingerprint and was used.
	status, body := w.call("GET", "/v1/access/member/ssh-keys", nil)
	if status != 200 || !strings.Contains(string(body), `"fingerprint":"SHA256:`) || strings.Contains(string(body), "ssh-ed25519 ") {
		t.Fatalf("the list of keys: %d %s", status, body)
	}
}

// Every way in that is not a fetch or a push of a repository the key's person may reach is refused, and nothing says why a repository
// is not there.
func TestOverSSHEveryOtherWayInIsRefused(t *testing.T) {
	w := startSSHWorld(t)
	w.waitRepository()
	other, _ := ownerKey(t, w.home, "unregistered")
	if out, err := w.git(w.home, other, "ls-remote", w.url("acme/payments.git")); err == nil {
		t.Errorf("a key nobody registered was let in: %s", out)
	}
	for _, path := range []string{"beta/payments.git", "acme/missing.git", "acme/payments/extra.git", "../acme/payments.git"} {
		if out, err := w.git(w.home, w.keyFile, "ls-remote", w.url(path)); err == nil {
			t.Errorf("%s was served: %s", path, out)
		}
	}
	out, err := w.ssh(w.keyFile, "ls /")
	if err == nil || strings.Contains(out, "bin") {
		t.Errorf("another command ran: %v %s", err, out)
	}
	if out, err = w.ssh(w.keyFile, "-tt", "git-upload-pack 'acme/payments.git'"); err == nil {
		t.Errorf("a terminal was given: %s", out)
	}
	if out, err = w.ssh(w.keyFile, "-T"); err != nil || !strings.Contains(out, "hell access is not provided") {
		t.Errorf("a login with no command: %v %q", err, out)
	}
	// A reader may fetch and a person without the right to push may not.
	w.denied.Store(true)
	if out, err = w.git(w.home, w.keyFile, "ls-remote", w.url("acme/payments.git")); err != nil {
		t.Errorf("a fetch without the right to push: %v %s", err, out)
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "x"}} {
		if out, err = w.git(dir, w.keyFile, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if out, err = w.git(dir, w.keyFile, "push", w.url("acme/payments.git"), "HEAD:refs/heads/denied"); err == nil {
		t.Errorf("a push without the right was accepted: %s", out)
	}
	w.denied.Store(false)
	if out, err = w.git(w.home, w.keyFile, "ls-remote", w.url("acme/payments.git")); err != nil || strings.Contains(out, "denied") {
		t.Errorf("the refused push left a ref: %v %s", err, out)
	}
}

// The push record names the way and the key for a push over SSH, and a context nobody set names none.
func TestAPushRecordCarriesTheWayAndTheKey(t *testing.T) {
	var seen api.TransportVia
	var found bool
	record := func(ctx context.Context, _ map[string]api.RefUpdate) error {
		seen, found = api.TransportViaFrom(ctx)
		return nil
	}
	result := role.PushResult{Push: role.Push{Updates: []role.RefUpdate{{Ref: "refs/heads/main", Old: "0", New: "1"}}}}
	over := transportNotifier{call: api.TransportCall{Record: record}, via: &api.TransportVia{Way: "ssh", Credential: "SHA256:abc"}}
	if err := over.PushReceived(t.Context(), result); err != nil || !found || seen.Way != "ssh" || seen.Credential != "SHA256:abc" {
		t.Fatalf("the record's context over SSH: %v %v %v", seen, found, err)
	}
	found = false
	if err := (transportNotifier{call: api.TransportCall{Record: record}}).PushReceived(t.Context(), result); err != nil || found {
		t.Fatalf("the record's context over HTTP names a way: %v %v", found, err)
	}
}

// testLog writes the server's log to the test's, so that a server that does not start says why.
type testLog struct{ t *testing.T }

func (l testLog) Write(p []byte) (int, error) {
	l.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}

// A host key that the server makes for itself is for a development server on this machine: with a listener that other machines reach,
// the server refuses to start rather than present a key no client has ever seen.
func TestAGeneratedHostKeyIsRefusedForAListenerOthersReach(t *testing.T) {
	git := gitArgs{listen: "127.0.0.1:1", root: "/x"}
	for address, refused := range map[string]bool{"127.0.0.1:2222": false, "[::1]:2222": false, ":2222": true, "0.0.0.0:2222": true, "10.0.0.5:2222": true, "localhost:2222": true, "nonsense": true} {
		err := sshArgs{listen: address, hostKeyFile: "/k", generate: true}.validate(git)
		if refused != errors.Is(err, errSSHGenerateNotLocal) {
			t.Errorf("%s: refused is %v, got %v", address, refused, err)
		}
	}
	if err := (sshArgs{listen: ":2222", hostKeyFile: "/k"}).validate(git); err != nil {
		t.Errorf("a given host key on every interface: %v", err)
	}
}

// While the storage is being checked, and for good after it failed, nothing is served over SSH: a fetch and a push are both refused
// before the address is looked at, as the HTTP door answers 503.
func TestOverSSHNothingIsServedBeforeTheStorageIsVerified(t *testing.T) {
	for name, gate := range map[string]*verifyGate{"checking": newVerifyGate(false), "failed": failedGate()} {
		h := sshHandler{gate: gate, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
		for _, service := range []string{gitssh.UploadPack, gitssh.ReceivePack} {
			var said bytes.Buffer
			s := gitssh.Session{Identity: gitssh.Identity{Data: access.SSHKeyOwner{}}, Err: &said}
			if code := h.Serve(t.Context(), s, gitssh.Command{Service: service, Organization: "acme", Repository: "payments"}); code == 0 || !strings.Contains(said.String(), "Storage not verified") {
				t.Errorf("%s, %s: code %d, said %q", name, service, code, said.String())
			}
		}
	}
}

func failedGate() *verifyGate {
	g := newVerifyGate(false)
	g.fail()
	return g
}
