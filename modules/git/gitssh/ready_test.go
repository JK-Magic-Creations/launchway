package gitssh

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Ready is the server's own state: no connection is made to ask it, so a readiness probe is no sign-in attempt of anyone.
func TestReadyIsTheListenersOwnStateAndMakesNoConnection(t *testing.T) {
	idle, err := New(Config{HostKeys: []ssh.Signer{newSigner(t)}, Handler: &recording{}, Clock: clock.NewFake(time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	if err = idle.Ready(); !errors.Is(err, ErrNotAccepting) {
		t.Errorf("a server that does not serve yet: %v, want ErrNotAccepting", err)
	}
	r := newRig(t, func(c *Config) { c.MaxConns = 2 })
	first, err := r.dial("git", r.client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeLogged(t, first) })
	if err = r.srv.Ready(); err != nil {
		t.Errorf("a server with room: %v", err)
	}
	second, err := r.dial("git", r.client)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeLogged(t, second) })
	if err = r.srv.Ready(); err != nil {
		t.Errorf("a server that has every connection taken is busy, not out of service: %v", err)
	}
	r.srv.Close()
	if err = r.srv.Ready(); !errors.Is(err, ErrNotAccepting) {
		t.Errorf("a server that was closed: %v, want ErrNotAccepting", err)
	}
}

// closeLogged closes a client connection at the end of a test, and says what went wrong if anything did.
func closeLogged(t *testing.T, c *ssh.Client) {
	t.Helper()
	if err := c.Close(); err != nil {
		t.Log(err)
	}
}
