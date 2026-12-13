package e2e_test

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// postgresRootVar names the root file system of the pinned PostgreSQL image on this machine, which the database
// tests give the judge. They fail, never skip, where it is not set.
const postgresRootVar = "LAUNCHWAY_JUDGE_POSTGRES"

// pins is this repository's pin file, which the fixtures carry.
func pins(t *testing.T) string {
	t.Helper()
	r, err := os.OpenRoot(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	b, err := r.ReadFile(database.PinFile)
	if err = errors.Join(err, r.Close()); err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// pinned is this repository's pin of the server, for this machine.
func pinned(t *testing.T) database.Pin {
	t.Helper()
	pin, err := database.PinFor([]byte(pins(t)), runtime.GOOS+"/"+runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	return pin
}

func postgresRoot(t *testing.T) string {
	t.Helper()
	root := os.Getenv(postgresRootVar)
	if root == "" {
		t.Fatalf("%s is not set: it must name the root file system of the pinned PostgreSQL image (its programs in usr/local/bin)", postgresRootVar)
	}
	r, err := os.OpenRoot(root)
	if err == nil {
		_, err = r.Stat("usr/local/bin/postgres")
		err = errors.Join(err, r.Close())
	}
	if err != nil {
		t.Fatalf("%s names no PostgreSQL image: %v", postgresRootVar, err)
	}
	return root
}

// psql runs psql of the image in a sandbox with the server's socket and password, with args after the connection's
// (the directory testdata is at /sql), and returns what it printed and its exit status.
func psql(t *testing.T, root, socket, password string, args ...string) sandbox.Result {
	t.Helper()
	res, err := realBwrap(t).Run(t.Context(), sandbox.Spec{Program: "/usr/local/bin/psql", System: root, Dir: "/", Timeout: proc.MaxTimeout, Limits: roomy,
		Args: append([]string{"-w", "-X", "-h", "/judge/db", "-U", database.Login, "-d", "postgres"}, args...),
		Env:  []string{"PATH=/usr/local/bin:/usr/bin:/bin", "PGPASSWORD=" + password, "HOME=/"},
		Mounts: []sandbox.Mount{{Source: socket, Target: "/judge/db", Access: sandbox.ReadOnly},
			{Source: filepath.Join(testlib.Root(t), "tools", "judge", "e2e", "testdata"), Target: "/sql", Access: sandbox.ReadOnly}}})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// login says whether password logs in to the server of socket.
func login(t *testing.T, root, socket, password string) bool {
	t.Helper()
	return psql(t, root, socket, password, "-c", `\conninfo`).ExitCode == 0
}

// startServer starts a server of the pinned image for the test, and returns its socket and password.
func startServer(t *testing.T, root string) (socket, password string) {
	t.Helper()
	p := database.Postgres{Sandbox: realBwrap(t), Root: root, Pin: pinned(t)}
	srv, stop, err := p.Start(t.Context(), writable(t), "/judge/db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if stopErr := stop(t.Context()); stopErr != nil {
			t.Error(stopErr)
		}
	})
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	password, _ = u.User.Password()
	return srv.Socket, password
}

// A test that asks the run's server to run a program (COPY ... TO PROGRAM, open to the run's superuser login) runs it
// in the server's sandbox, which sees none of this machine's files: nothing starts here. What the test does to its
// server (a role, a database) is not in the server of the next run.
func TestDatabaseAProgramRunsInTheServersSandbox(t *testing.T) {
	root := postgresRoot(t)
	marker := filepath.Join(t.TempDir(), "marker")
	socket, password := startServer(t, root)
	res := psql(t, root, socket, password, "-v", "marker=touch "+marker, "-f", "/sql/program.sql")
	held := psql(t, root, socket, password, "-f", "/sql/leftovers.sql")
	if !strings.Contains(string(res.Stdout), "COPY 1") || !strings.Contains(string(held.Stdout), "roles=1") || !strings.Contains(string(held.Stdout), "databases=1") {
		t.Fatalf("the server did not do what the test asked, so the test proves nothing:\n%s%s%s", res.Stdout, res.Stderr, held.Stdout)
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Fatalf("a program the server ran reached this machine: %v", err)
	}
	socket, password = startServer(t, root)
	next := psql(t, root, socket, password, "-f", "/sql/leftovers.sql")
	if out := string(next.Stdout); next.ExitCode != 0 || !strings.Contains(out, "roles=0") || !strings.Contains(out, "databases=0") {
		t.Fatalf("the next server holds what the last test did:\n%s%s", next.Stdout, next.Stderr)
	}
}

// The pinned server runs as a process of the judge, in a sandbox on the image's own files: it answers on its socket
// with the run's password and with no other, and its stop ends it and removes its files.
func TestDatabaseServerProcess(t *testing.T) {
	root := postgresRoot(t)
	p := database.Postgres{Sandbox: realBwrap(t), Root: root, Pin: pinned(t)}
	dir := filepath.Join(writable(t), "db")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	srv, stop, err := p.Start(t.Context(), dir, "/judge/db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if stopErr := stop(t.Context()); stopErr != nil {
			t.Error(stopErr)
		}
	}()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	if !login(t, root, srv.Socket, password) {
		t.Fatal("the run's password does not log in")
	}
	if login(t, root, srv.Socket, "not-the-password") {
		t.Fatal("a wrong password logged in")
	}
	if err = stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the server's directory outlived its stop: %v", err)
	}
}

// A server whose files are not those the pin hashes, or whose programs report another release, is refused before it
// starts.
func TestDatabaseServerOfAnotherRelease(t *testing.T) {
	release, files := pinned(t), pinned(t)
	release.Release = "16.0"
	files.Files = strings.Repeat("0", 64)
	for _, pin := range []database.Pin{release, files} {
		p := database.Postgres{Sandbox: realBwrap(t), Root: postgresRoot(t), Pin: pin}
		if _, _, err := p.Start(t.Context(), writable(t), "/judge/db"); !errors.Is(err, database.ErrVersion) {
			t.Fatalf("%+v: got %v", pin, err)
		}
	}
}

// serverProcesses lists the processes whose command line names the server of the run directory name.
func serverProcesses(t *testing.T, name string) string {
	t.Helper()
	res, err := proc.Run(t.Context(), proc.Command{Program: "pgrep", Args: []string{"-a", "-f", "cluster_name=" + name + "|postgres: " + name + ":"},
		Env: []string{"PATH=" + os.Getenv("PATH")}, Timeout: proc.MaxTimeout})
	if err != nil && res.ExitCode != 1 {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// A judge that is killed outright (SIGKILL: no handler of its runs) leaves no server behind: the server's sandbox
// dies with its parent, and every process of the server with the sandbox's process namespace.
func TestJudgeKilledLeavesNoServer(t *testing.T) {
	j := build(t)
	root := postgresRoot(t)
	proxy := t.TempDir()
	for _, f := range []string{"ready", "hold"} {
		if err := syscall.Mkfifo(filepath.Join(proxy, f), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	repo := lite(t, map[string]*string{"scripts/ci/test-postgres.sh": text("echo a laptop's server\n"),
		database.PinFile: text(pins(t))})
	// The check of the change says it runs, then waits for ever: the judge is killed while its server is up.
	change(t, repo, map[string]string{"app-check.sh": "echo up > /judge/proxy/ready\ncat /judge/proxy/hold\n"})
	fifos, err := os.OpenRoot(proxy)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if closeErr := fifos.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	}()
	scratch := writable(t)
	ctx, kill := context.WithCancel(t.Context())
	defer kill()
	judged := spawn.Go(ctx, "judge", func(ctx context.Context) error {
		_, runErr := proc.Run(ctx, proc.Command{Program: j.binary, Dir: repo, Timeout: proc.MaxTimeout,
			Args: []string{"-cache", j.cache, "-cgroup", j.cgroup, "-scratch", scratch, "-proxy", proxy, "-postgres", root, "refs/heads/main"},
			Env:  []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "GIT_TERMINAL_PROMPT=0"}})
		// A judge that ended before its gate said it runs releases the wait below, which then finds no server.
		if f, openErr := fifos.OpenFile("ready", os.O_RDWR, 0); openErr == nil {
			runErr = errors.Join(runErr, f.Close())
		}
		return runErr
	})
	ready := spawn.Go(t.Context(), "ready", func(context.Context) error {
		f, openErr := fifos.Open("ready") // returns when the gate opens it to write
		if openErr != nil {
			return openErr
		}
		return f.Close()
	})
	if err = ready.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	dirs, err := filepath.Glob(filepath.Join(scratch, "judge.*", "db.*"))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("the run's server directory: %q %v", dirs, err)
	}
	name := filepath.Base(dirs[0])
	if serverProcesses(t, name) == "" {
		t.Fatal("no server is running while the gate runs: the test would prove nothing")
	}
	kill() // proc ends a command whose context ends with SIGKILL, to the judge's process only
	if err = judged.Wait(t.Context()); err == nil {
		t.Fatal("the judge ended normally")
	}
	// The kernel ends the sandbox's processes after the judge's end, not with it: look until they are gone.
	for range 2000 {
		if serverProcesses(t, name) == "" {
			return
		}
	}
	t.Fatalf("a server outlived the judge:\n%s", serverProcesses(t, name))
}
