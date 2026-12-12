package database_test

import (
	"errors"
	"net/url"
	"os"
	"regexp"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
)

func podman(t *testing.T) database.Podman {
	t.Helper()
	testlib.NeedTool(t, "podman")
	env, err := database.HostEnv()
	if err != nil {
		t.Fatal(err)
	}
	p := database.Podman{Program: "podman", Env: env}
	if err := p.Probe(t.Context()); err != nil {
		t.Fatal(err)
	}
	return p
}

// query runs one statement with psql in a container of its own that sees only the socket directory, and returns
// whether it succeeded.
func query(t *testing.T, p database.Podman, srv database.Server, u string) bool {
	t.Helper()
	_, err := proc.Run(t.Context(), proc.Command{Program: p.Program, Env: p.Env, Timeout: proc.MaxTimeout, Args: []string{
		"run", "--rm", "--pull=never", "--network=none", "--userns=keep-id", "-v", srv.Socket + ":/judge/db:Z",
		"--entrypoint", "psql", database.Image, u, "-c", "select 1"}})
	return err == nil
}

// reachedOnItsPort checks that each run reaches its own server on a port of its own on the loopback interface.
func reachedOnItsPort(t *testing.T, p database.Podman, a, b database.Server) {
	t.Helper()
	if !queryTCP(t, p, a.TCP) || !queryTCP(t, p, b.TCP) || a.TCP == b.TCP {
		t.Fatalf("a run cannot reach its own server on its port: %q %q", a.TCP, b.TCP)
	}
	if tcp, err := url.Parse(a.TCP); err != nil || tcp.Hostname() != "127.0.0.1" {
		t.Fatalf("the port is not on the loopback interface: %q", a.TCP)
	}
}

// queryTCP runs one statement with psql in a container that shares the host's network, through the server's port.
func queryTCP(t *testing.T, p database.Podman, u string) bool {
	t.Helper()
	_, err := proc.Run(t.Context(), proc.Command{Program: p.Program, Env: p.Env, Timeout: proc.MaxTimeout, Args: []string{
		"run", "--rm", "--pull=never", "--network=host", "--entrypoint", "psql", database.Image, u, "-c", "select 1"}})
	return err == nil
}

func start(t *testing.T, p database.Podman) (database.Server, func() error) {
	t.Helper()
	srv, stop, err := p.Start(t.Context(), t.TempDir(), "/judge/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := cleanup.Context()
		defer cancel()
		if err := stop(ctx); err != nil {
			t.Error(err)
		}
	})
	return srv, func() error { return stop(t.Context()) }
}

func TestEachRunHasItsOwnServer(t *testing.T) {
	p := podman(t)
	a, stopA := start(t, p)
	b, _ := start(t, p)
	ua, err := url.Parse(a.URL)
	if err != nil {
		t.Fatal(err)
	}
	ub, err := url.Parse(b.URL)
	if err != nil {
		t.Fatal(err)
	}
	pa, _ := ua.User.Password()
	pb, _ := ub.User.Password()
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(pa) || pa == pb || a.Socket == b.Socket {
		t.Fatalf("the runs share a password or a socket: %q %q", a, b)
	}
	if ua.Query().Get("host") != "/judge/db" || ua.User.Username() != database.Login {
		t.Fatalf("the URL: %s", a.URL)
	}
	if !query(t, p, a, a.URL) || !query(t, p, b, b.URL) {
		t.Fatal("a run cannot reach its own server")
	}
	reachedOnItsPort(t, p, a, b)
	ua.User = url.UserPassword(database.Login, pb)
	if query(t, p, a, ua.String()) {
		t.Fatal("one run's password opens the other run's server")
	}
	if err := stopA(); err != nil {
		t.Fatal(err)
	}
	if query(t, p, a, a.URL) || queryTCP(t, p, a.TCP) {
		t.Fatal("the server answers after it was stopped")
	}
	if err := stopA(); err != nil {
		t.Fatalf("a second stop: %v", err)
	}
}

func TestAMachineWithoutPodmanIsRefused(t *testing.T) {
	p := database.Podman{Program: "/nonexistent/podman", Env: []string{}}
	if err := p.Probe(t.Context()); !errors.Is(err, database.ErrUnavailable) {
		t.Fatalf("got %v", err)
	}
	dir := t.TempDir()
	if _, _, err := p.Start(t.Context(), dir, "/judge/db"); !errors.Is(err, database.ErrStart) {
		t.Fatalf("a start without podman: %v", err)
	}
	if _, err := os.Stat(dir + "/pw/pw"); err == nil {
		t.Fatal("the password file was left behind")
	}
}
