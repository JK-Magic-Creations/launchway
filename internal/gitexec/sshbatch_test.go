package gitexec

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// Git over ssh, started here, never waits for a person: the ssh command
// defaults to batch mode and ssh is told never to use an askpass program.
func TestSSHDefaultsToBatchMode(t *testing.T) {
	env, cfg, err := Spec{Inherit: Remote}.build()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(cfg, "\n"), "core.sshCommand=ssh -oBatchMode=yes") {
		t.Errorf("the default ssh command is not in batch mode: %v", cfg)
	}
	if !strings.Contains("\n"+strings.Join(env, "\n")+"\n", "\nSSH_ASKPASS_REQUIRE=never\n") {
		t.Error("SSH_ASKPASS_REQUIRE=never is not set")
	}
	// An ssh command somebody named is theirs, as given.
	_, cfg, err = Spec{Inherit: Remote, SSHCommand: "/opt/ssh -i /key"}.build()
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(cfg, "\n"), "core.sshCommand=/opt/ssh -i /key") {
		t.Errorf("an explicit ssh command was changed: %v", cfg)
	}
}

// A real ssh server that wants a password finds git unable to ask for one: the
// fetch fails at once.
func TestFetchOverSSHFailsInsteadOfAsking(t *testing.T) {
	if _, err := exec.LookPath("ssh"); err != nil {
		t.Skip("no ssh client installed")
	}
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
	defer ln.Close()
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
	_, port, _ := net.SplitHostPort(ln.Addr().String())

	// A stand-in ssh first on PATH records how git started it.
	dir := t.TempDir()
	log := filepath.Join(dir, "args")
	fake := "#!/bin/sh\necho \"$@\" >> '" + log + "'\nexit 255\n"
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	url := "ssh://someone@127.0.0.1:" + port + "/team/app.git"
	if _, err := Run(ctx, Spec{Dir: dir, Args: []string{"ls-remote", url}, Inherit: Remote}); err == nil {
		t.Fatal("ls-remote over ssh succeeded against a server that refuses everyone")
	}
	if b, _ := os.ReadFile(log); !strings.Contains(string(b), "-oBatchMode=yes") {
		t.Errorf("git started ssh without batch mode: %q", b)
	}

	// The real ssh: refused at once, and no time spent waiting for a person.
	t.Setenv("PATH", strings.TrimPrefix(os.Getenv("PATH"), dir+string(os.PathListSeparator)))
	start := time.Now()
	res, err := Run(ctx, Spec{Dir: dir, Args: []string{"ls-remote", url}, Inherit: Remote,
		Env: []string{"GIT_SSH_COMMAND=ssh -oBatchMode=yes -oStrictHostKeyChecking=no -oUserKnownHostsFile=/dev/null"}})
	if err == nil {
		t.Fatal("ls-remote over ssh succeeded against a server that refuses everyone")
	}
	if d := time.Since(start); d > 15*time.Second {
		t.Errorf("the fetch took %v: something waited", d)
	}
	if strings.Contains(strings.ToLower(res.Stderr), "password:") {
		t.Errorf("a password was asked for: %s", res.Stderr)
	}
}
