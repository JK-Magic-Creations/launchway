package gitssh

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

func TestACommandIsReadOnlyInItsExactForm(t *testing.T) {
	good := map[string]Command{
		"git-upload-pack 'acme/shop.git'":    {Service: UploadPack, Organization: "acme", Repository: "shop"},
		"git-upload-pack '/acme/shop.git'":   {Service: UploadPack, Organization: "acme", Repository: "shop"},
		`git-receive-pack "acme/shop"`:       {Service: ReceivePack, Organization: "acme", Repository: "shop"},
		"git-receive-pack acme/old.name.git": {Service: ReceivePack, Organization: "acme", Repository: "old.name"},
	}
	for line, want := range good {
		got, err := ParseCommand(line)
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", line, got, err)
		}
	}
	for _, line := range []string{
		"", "ls", "git-upload-pack", "git-upload-pack ''", "git-upload-pack 'acme'", "git-upload-pack 'a/b/c.git'", "git-upload-pack 'acme/shop.git' extra",
		"git-upload-pack 'acme/shop.git'; ls", "git-upload-pack $(id)", "git-upload-archive 'acme/shop.git'", "git-upload-pack '../shop.git'",
		"git-upload-pack 'acme/..'", "git-upload-pack 'acme/.git'", "git-upload-pack 'acme/sh op.git'", "git-upload-pack \x00",
		"git-upload-pack  'acme/shop.git'", "sh -c 'git-upload-pack acme/shop.git'", strings.Repeat("a", 100) + " x",
	} {
		if got, err := ParseCommand(line); err == nil || !errors.Is(err, ErrCommand) {
			t.Errorf("%q was accepted: %+v", line, got)
		}
	}
}

func writeKey(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKey(priv, "")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, pem.EncodeToMemory(block), mode); err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestAHostKeyIsReadOnlyFromAFileOnlyItsOwnersCanRead(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good")
	writeKey(t, good, 0o600)
	signers, err := LoadHostKeys(good, false)
	if err != nil || len(signers) != 1 || !strings.HasPrefix(Fingerprint(signers[0]), "SHA256:") {
		t.Fatalf("a good key: %v", err)
	}
	group := filepath.Join(dir, "group")
	writeKey(t, group, 0o640)
	if _, err = LoadHostKeys(group, false); err != nil {
		t.Errorf("a key its group can read: %v", err)
	}
	world := filepath.Join(dir, "world")
	writeKey(t, world, 0o604)
	junk := filepath.Join(dir, "junk")
	if err = os.WriteFile(junk, []byte("not a key"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "missing")
	for name, path := range map[string]string{"world readable": world, "not a key": junk, "missing": missing, "a directory": dir, "no name": ""} {
		if _, err = LoadHostKeys(path, false); err == nil || !errors.Is(err, ErrHostKey) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A key is made only when asked, once, and with the mode of its owner alone.
	if _, err = LoadHostKeys(missing, true); err != nil {
		t.Fatalf("generate: %v", err)
	}
	info, err := os.Stat(missing)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the made key: %v %v", info, err)
	}
	first, err := LoadHostKeys(missing, true)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadHostKeys(missing, false)
	if err != nil || Fingerprint(first[0]) != Fingerprint(again[0]) {
		t.Error("a second start made another key")
	}
}

// closeIt closes what a test opened; a connection that is closed already is no failure.
func closeIt(t *testing.T, c io.Closer) {
	t.Helper()
	if err := c.Close(); err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
		t.Errorf("closing: %v", err)
	}
}

// newSigner makes a key for a client or a server.
func newSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

type recording struct {
	mu     sync.Mutex
	known  map[string]bool
	served []Command
	used   int
	asked  int
	hold   chan struct{}
}

func (r *recording) looked() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.asked
}

func (r *recording) Authenticate(_ context.Context, key ssh.PublicKey, _ netip.Addr) (Identity, error) {
	r.mu.Lock()
	r.asked++
	r.mu.Unlock()
	if !r.known[ssh.FingerprintSHA256(key)] {
		return Identity{}, errors.New("unknown key")
	}
	return Identity{Name: "tester"}, nil
}

func (r *recording) Used(context.Context, Identity, netip.Addr) {
	r.mu.Lock()
	r.used++
	r.mu.Unlock()
}

func (*recording) Greeting(id Identity) string { return "Hello " + id.Name + "\nno shell" }

func (r *recording) Serve(_ context.Context, s Session, c Command) int {
	r.mu.Lock()
	r.served = append(r.served, c)
	r.mu.Unlock()
	if r.hold != nil {
		<-r.hold
	}
	if _, err := io.WriteString(s.Out, "served "+c.Repository+" "+c.Protocol); err != nil {
		return 1
	}
	return 0
}

type rig struct {
	t      *testing.T
	srv    *Server
	h      *recording
	addr   string
	signer ssh.Signer
	client ssh.Signer
	clk    *clock.Fake
}

func newRig(t *testing.T, tune func(*Config)) *rig {
	t.Helper()
	host, client := newSigner(t), newSigner(t)
	h := &recording{known: map[string]bool{ssh.FingerprintSHA256(client.PublicKey()): true}}
	clk := clock.NewFake(time.Now()) // the connections' deadlines are real, so the fake starts at the machine's time
	cfg := Config{HostKeys: []ssh.Signer{host}, Handler: h, Clock: clk}
	if tune != nil {
		tune(&cfg)
	}
	srv, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()
	t.Cleanup(func() {
		srv.Close()
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
		wait, stop := context.WithTimeout(t.Context(), 10*time.Second)
		defer stop()
		if err := srv.Wait(wait); err != nil && !errors.Is(err, context.Canceled) { // the test's own context is over by now
			t.Errorf("wait: %v", err)
		}
	})
	return &rig{t: t, srv: srv, h: h, addr: ln.Addr().String(), signer: host, client: client, clk: clk}
}

func (r *rig) dial(user string, key ssh.Signer) (*ssh.Client, error) {
	return ssh.Dial("tcp", r.addr, &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(key)}, HostKeyCallback: ssh.FixedHostKey(r.signer.PublicKey()), Timeout: 5 * time.Second})
}

func (r *rig) run(c *ssh.Client, line string, env ...string) (string, error) {
	r.t.Helper()
	sess, err := c.NewSession()
	if err != nil {
		return "", err
	}
	defer closeIt(r.t, sess)
	for _, e := range env {
		name, value, _ := strings.Cut(e, "=")
		if err = sess.Setenv(name, value); err != nil {
			return "", err
		}
	}
	out, err := sess.Output(line)
	return string(out), err
}

func TestAKeyThatTheHandlerKnowsRunsOneGitCommand(t *testing.T) {
	r := newRig(t, nil)
	c, err := r.dial("git", r.client)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, c)
	out, err := r.run(c, "git-upload-pack 'acme/shop.git'", "GIT_PROTOCOL=version=2")
	if err != nil || out != "served shop version=2" {
		t.Fatalf("a fetch: %q %v", out, err)
	}
	r.h.mu.Lock()
	defer r.h.mu.Unlock()
	if len(r.h.served) != 1 || r.h.used != 1 {
		t.Errorf("served %+v, used %d", r.h.served, r.h.used)
	}
}

func TestEverythingButAGitCommandIsRefused(t *testing.T) {
	r := newRig(t, nil)
	c, err := r.dial("git", r.client)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, c)
	if _, err = r.run(c, "ls /"); err == nil {
		t.Error("another command ran")
	}
	if _, err = r.run(c, "git-upload-pack 'acme/shop.git'", "LD_PRELOAD=/x"); err == nil {
		t.Error("an environment variable was set")
	}
	if _, err = r.run(c, "git-upload-pack 'acme/shop.git'", "GIT_PROTOCOL=version=2;ls"); err == nil {
		t.Error("an invalid protocol value was taken")
	}
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err = sess.RequestPty("xterm", 24, 80, ssh.TerminalModes{}); err == nil {
		t.Error("a terminal was given")
	}
	if err = sess.RequestSubsystem("sftp"); err == nil {
		t.Error("a subsystem was started")
	}
	closeIt(t, sess)
	if forwarded, _, ferr := c.SendRequest("tcpip-forward", true, ssh.Marshal(struct {
		Host string
		Port uint32
	}{"127.0.0.1", 9999})); forwarded {
		t.Errorf("a port was forwarded: %v", ferr)
	}
	if _, _, err = c.OpenChannel("direct-tcpip", ssh.Marshal(struct {
		Host     string
		Port     uint32
		OrigHost string
		OrigPort uint32
	}{"127.0.0.1", 22, "127.0.0.1", 1})); err == nil {
		t.Error("a forwarded connection was opened")
	}
	if r.srv.Addr() == nil {
		t.Error("a running server has no address")
	}
}

func TestALoginWithNoCommandIsGreetedAndGivenNoShell(t *testing.T) {
	r := newRig(t, nil)
	c, err := r.dial("git", r.client)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, c)
	sess, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, sess)
	out, err := sess.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = sess.Shell(); err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "Hello tester") || !strings.Contains(string(text), "no shell") {
		t.Errorf("the greeting: %q", text)
	}
}

func TestAKeyOrAUserTheServerDoesNotAcceptIsRefused(t *testing.T) {
	r := newRig(t, nil)
	stranger := newSigner(t)
	if c, err := r.dial("git", stranger); err == nil {
		closeIt(t, c)
		t.Error("an unknown key was let in")
	}
	if c, err := r.dial("root", r.client); err == nil {
		closeIt(t, c)
		t.Error("a user other than git was let in")
	}
	// A password is no way in.
	if c, err := ssh.Dial("tcp", r.addr, &ssh.ClientConfig{User: "git", Auth: []ssh.AuthMethod{ssh.Password("x")}, HostKeyCallback: ssh.FixedHostKey(r.signer.PublicKey())}); err == nil {
		closeIt(t, c)
		t.Error("a password was accepted")
	}
}

func TestAnAddressThatKeepsFailingIsBannedForAWhile(t *testing.T) {
	r := newRig(t, func(c *Config) { c.FailLimit = 3 })
	stranger := newSigner(t)
	for range 3 {
		if c, err := r.dial("git", stranger); err == nil {
			closeIt(t, c)
		}
	}
	// The server counts a failure when its side of the handshake ends, which may be after the client has seen it fail.
	until(t, "the address is banned", func() bool { return refusedAtTheDoor(t, r.addr) })
	if c, err := r.dial("git", r.client); err == nil {
		closeIt(t, c)
		t.Error("a banned address was let in")
	}
	r.clk.Advance(6 * time.Minute)
	c, err := r.dial("git", r.client)
	if err != nil {
		t.Fatalf("after the ban: %v", err)
	}
	closeIt(t, c)
}

func TestConnectionsAreBoundedForOneSourceAndForOneKey(t *testing.T) {
	r := newRig(t, func(c *Config) { c.MaxPerAddr = 2 })
	var open []*ssh.Client
	defer func() {
		for _, c := range open {
			closeIt(t, c)
		}
	}()
	for i := range 2 {
		c, err := r.dial("git", r.client)
		if err != nil {
			t.Fatalf("connection %d: %v", i, err)
		}
		open = append(open, c)
	}
	if c, err := r.dial("git", r.client); err == nil {
		closeIt(t, c)
		t.Error("a third connection from one address was let in")
	}
	r2 := newRig(t, func(c *Config) { c.MaxPerKey = 1 })
	first, err := r2.dial("git", r2.client)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, first)
	if c, err := r2.dial("git", r2.client); err == nil {
		// The key's bound is applied once the connection has signed in, so the first channel is what is refused.
		if _, err = r2.run(c, "git-upload-pack 'acme/shop.git'"); err == nil {
			t.Error("a second connection of one key was served")
		}
		closeIt(t, c)
	}
}

func TestAConfigurationIsCheckedAndANegativeLimitIsRefused(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Error("an empty configuration was accepted")
	}
	r := newRig(t, nil)
	if _, err := New(Config{HostKeys: []ssh.Signer{r.signer}, Handler: r.h, Clock: r.clk, MaxConns: -1}); err == nil {
		t.Error("a negative limit was accepted")
	}
}
