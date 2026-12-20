package gitssh

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// until runs try every few milliseconds until it says it is done, which the server's work after a client has left may take a moment to
// reach.
func until(t *testing.T, what string, try func() bool) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	done := false
	if err := wait.Every(ctx, 5*time.Millisecond, func(context.Context) {
		if try() {
			done = true
			stop()
		}
	}); err != nil && !done {
		t.Fatalf("%s: %v", what, err)
	}
	if !done {
		t.Fatalf("%s: it did not happen", what)
	}
}

// refusedAtTheDoor is whether a new connection is turned away with a sentence before any handshake.
func refusedAtTheDoor(t *testing.T, addr string) bool {
	t.Helper()
	nc, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, nc)
	if err = nc.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(nc)
	return err == nil && strings.Contains(string(text), "too many")
}

func TestAClientThatConnectsAndLeavesCountsAgainstItsAddress(t *testing.T) {
	r := newRig(t, func(c *Config) { c.FailLimit = 3 })
	for range 3 {
		nc, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(t.Context(), "tcp", r.addr)
		if err != nil {
			t.Fatal(err)
		}
		closeIt(t, nc) // no handshake at all: the connection ends the way a scan does
	}
	until(t, "the address is refused", func() bool { return refusedAtTheDoor(t, r.addr) })
}

func TestNewConnectionsFromOneAddressAreRateLimited(t *testing.T) {
	r := newRig(t, func(c *Config) { c.ConnRate = 3; c.FailLimit = 1000 })
	for i := range 3 {
		if refusedAtTheDoor(t, r.addr) {
			t.Fatalf("connection %d was refused too soon", i)
		}
	}
	if !refusedAtTheDoor(t, r.addr) {
		t.Fatal("a fourth new connection within the window was let in")
	}
	r.clk.Advance(2 * time.Minute)
	if refusedAtTheDoor(t, r.addr) {
		t.Fatal("the rate did not recover when the window passed")
	}
}

func TestAConnectionMayAskAboutOnlySoManyKeys(t *testing.T) {
	r := newRig(t, func(c *Config) { c.MaxLookups = 2 })
	var keys []ssh.Signer
	for range 5 {
		keys = append(keys, newSigner(t))
	}
	c, err := ssh.Dial("tcp", r.addr, &ssh.ClientConfig{User: "git", Auth: []ssh.AuthMethod{ssh.PublicKeys(keys...)},
		HostKeyCallback: ssh.FixedHostKey(r.signer.PublicKey()), Timeout: 5 * time.Second})
	if err == nil {
		closeIt(t, c)
		t.Fatal("a client of unknown keys signed in")
	}
	if got := r.h.looked(); got != 2 {
		t.Errorf("the handler was asked about %d keys, want 2", got)
	}
}

func TestAConnectionHoldsOnlySoManySessions(t *testing.T) {
	r := newRig(t, func(c *Config) { c.MaxSessions = 2 })
	r.h.hold = make(chan struct{})
	defer close(r.h.hold)
	c, err := r.dial("git", r.client)
	if err != nil {
		t.Fatal(err)
	}
	defer closeIt(t, c)
	for i := range 2 {
		holdASession(t, c, i)
	}
	if s, serr := c.NewSession(); serr == nil {
		closeIt(t, s)
		t.Error("a third session was opened on a connection that may hold two")
	}
}

// holdASession opens a session and starts a command that the handler holds until the test ends.
func holdASession(t *testing.T, c *ssh.Client, i int) {
	t.Helper()
	s, err := c.NewSession()
	if err != nil {
		t.Fatalf("session %d: %v", i, err)
	}
	t.Cleanup(func() { closeIt(t, s) })
	if err = s.Start("git-upload-pack 'acme/shop.git'"); err != nil {
		t.Fatalf("session %d start: %v", i, err)
	}
}
