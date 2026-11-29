package testlib_test

import (
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// dangerousEnv puts the process in the state of a developer's desktop
// session: a graphical askpass program is configured and usable, and nothing
// else would stop a client from using it. It returns the marker file the
// askpass program writes when anything runs it. The test's changes to the
// environment are undone when it ends.
func dangerousEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "asked")
	script := filepath.Join(dir, "askpass.sh")
	body := "#!/bin/sh\necho \"$1\" >> '" + marker + "'\necho nope\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	// Register every variable NoPrompt touches so it is restored afterwards.
	for _, k := range []string{"SSH_ASKPASS", "SSH_ASKPASS_REQUIRE", "DISPLAY", "WAYLAND_DISPLAY", "SSH_AUTH_SOCK",
		"GIT_ASKPASS", "GIT_TERMINAL_PROMPT", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL", "GIT_SSH_COMMAND", "GIT_SSH"} {
		t.Setenv(k, "x")
		os.Unsetenv(k)
	}
	os.Setenv("SSH_ASKPASS", script)
	os.Setenv("SSH_ASKPASS_REQUIRE", "force")
	os.Setenv("DISPLAY", ":0")
	t.Setenv("HOME", filepath.Join(dir, "home"))
	return marker
}

func asked(t *testing.T, marker string) {
	t.Helper()
	if b, err := os.ReadFile(marker); err == nil {
		t.Fatalf("a client asked a person for credentials through SSH_ASKPASS: %q", b)
	}
}

// A server that wants a username and password must find Git unable to ask a
// person for them.
func TestGitCannotPromptAfterNoPrompt(t *testing.T) {
	marker := dangerousEnv(t)
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("WWW-Authenticate", `Basic realm="repo"`)
		http.Error(w, "authentication required", http.StatusUnauthorized)
	}))
	defer srv.Close()

	testlib.NoPrompt()

	cmd := exec.Command("git", "ls-remote", srv.URL+"/team/app.git")
	cmd.Dir = t.TempDir()
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // no terminal to prompt on either
	out, err := cmd.CombinedOutput()
	if err == nil {
		t.Fatalf("git ls-remote succeeded against a server that refuses everyone:\n%s", out)
	}
	if hits == 0 {
		t.Fatalf("git never reached the server (the test proves nothing):\n%s", out)
	}
	asked(t, marker)
}

// passwordOnlyServer is an ssh server that offers only password
// authentication and refuses every password, so a client that can ask a
// person for one will.
func passwordOnlyServer(t *testing.T) (addr string) {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
		return nil, os.ErrPermission
	}}
	cfg.AddHostKey(signer)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				c.SetDeadline(time.Now().Add(20 * time.Second))
				if sc, _, _, err := ssh.NewServerConn(c, cfg); err == nil {
					sc.Close()
				}
			}()
		}
	}()
	return ln.Addr().String()
}

// An ssh client, run by hand or by Git, must not ask for a password either.
func TestSSHCannotPromptAfterNoPrompt(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh client installed")
	}
	marker := dangerousEnv(t)
	addr := passwordOnlyServer(t)
	host, port, _ := net.SplitHostPort(addr)

	testlib.NoPrompt()

	opts := []string{"-p", port, "-oStrictHostKeyChecking=no", "-oUserKnownHostsFile=/dev/null",
		"-oPreferredAuthentications=password", "-oNumberOfPasswordPrompts=1", "-oConnectTimeout=10"}
	run := func(name string, cmd *exec.Cmd) {
		t.Helper()
		cmd.Dir = t.TempDir()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("%s succeeded against a server that refuses every password:\n%s", name, out)
		}
		if !strings.Contains(string(out), "ermission denied") && !strings.Contains(string(out), "No such device") {
			t.Logf("%s: %s", name, out) // refused one way or another; what matters is the marker
		}
		asked(t, marker)
	}
	run("ssh", exec.Command("ssh", append(opts, "someone@"+host, "true")...))

	git := exec.Command("git", "ls-remote", "ssh://someone@"+host+":"+port+"/team/app.git")
	git.Env = append(os.Environ(), "GIT_SSH_COMMAND="+os.Getenv("GIT_SSH_COMMAND")+" -oStrictHostKeyChecking=no -oUserKnownHostsFile=/dev/null -oPreferredAuthentications=password -oConnectTimeout=10")
	run("git over ssh", git)
}

// NoPrompt leaves nothing that can reach a person or an agent.
func TestNoPromptEnvironment(t *testing.T) {
	dangerousEnv(t)
	os.Setenv("SSH_AUTH_SOCK", "/run/user/1000/agent.sock")
	os.Setenv("WAYLAND_DISPLAY", "wayland-0")
	testlib.NoPrompt()
	for _, k := range []string{"SSH_ASKPASS", "DISPLAY", "WAYLAND_DISPLAY", "SSH_AUTH_SOCK"} {
		if v, ok := os.LookupEnv(k); ok {
			t.Errorf("%s is still set to %q", k, v)
		}
	}
	for k, want := range map[string]string{"SSH_ASKPASS_REQUIRE": "never", "GIT_ASKPASS": "/bin/false", "GIT_TERMINAL_PROMPT": "0", "GIT_SSH_COMMAND": "ssh -oBatchMode=yes"} {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}
