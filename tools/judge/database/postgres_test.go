package database_test

import (
	"context"
	"errors"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/database"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// fake is a sandbox that answers each of the server's programs from a script, and records the specs. The server
// program blocks until its context ends, as a server does.
type fake struct {
	mu      sync.Mutex
	specs   []sandbox.Spec
	answers map[string]sandbox.Result
	errs    map[string]error
	seenPW  string
	// serverEnds makes the server end at once, as one that fails to start does. breachAtStart makes it go past that
	// limit while it starts, before it is ready. A limit sent on breach makes a ready server go past it then: only when
	// the test sends it, so the order of the two is the test's.
	serverEnds    bool
	breachAtStart string
	breach        chan string
}

func (f *fake) Run(ctx context.Context, spec sandbox.Spec) (sandbox.Result, error) {
	name := filepath.Base(spec.Program)
	f.mu.Lock()
	f.specs = append(f.specs, spec)
	f.mu.Unlock()
	if name == "initdb" {
		for _, m := range spec.Mounts {
			if m.Target == "/judge/pginit" {
				b, err := os.ReadFile(filepath.Join(m.Source, "pw"))
				if err != nil {
					return sandbox.Result{}, err
				}
				f.mu.Lock()
				f.seenPW = strings.TrimSpace(string(b))
				f.mu.Unlock()
			}
		}
	}
	if err := f.errs[name]; err != nil {
		return sandbox.Result{}, err
	}
	if name == "postgres" && len(spec.Args) > 0 && spec.Args[0] == "-D" {
		return f.serve(ctx, spec)
	}
	return f.answers[name], nil
}

// serve is the server program: it starts, then runs until its context ends or the test makes it go past a limit.
func (f *fake) serve(ctx context.Context, spec sandbox.Spec) (sandbox.Result, error) {
	if f.serverEnds {
		return sandbox.Result{ExitCode: 1, Stderr: []byte("FATAL: no shared memory")}, nil
	}
	// The server writes its state into postmaster.pid as it starts: first starting, then ready.
	for _, state := range []string{"starting", "ready"} {
		if state == "ready" && f.breachAtStart != "" {
			return sandbox.Result{ExitCode: -1, Breach: f.breachAtStart}, nil
		}
		if err := os.WriteFile(filepath.Join(spec.Mounts[0].Source, "postmaster.pid"), []byte("1\n/judge/pgdata\n0\n5432\n/judge/db\n\n0 0\n"+state+"\n"), 0o600); err != nil {
			return sandbox.Result{}, err
		}
	}
	select {
	case limit := <-f.breach:
		return sandbox.Result{ExitCode: -1, Breach: limit}, nil
	case <-ctx.Done():
		return sandbox.Result{ExitCode: -1}, ctx.Err()
	}
}

func good() *fake {
	return &fake{answers: map[string]sandbox.Result{"postgres": {Stdout: []byte("postgres (PostgreSQL) 17.12\n")}}, errs: map[string]error{}}
}

// root is an image's root file system with the server's programs and a postgres user.
func root(t *testing.T, passwdFile string) string {
	t.Helper()
	r := t.TempDir()
	for name, body := range map[string]string{"usr/local/bin/postgres": "", "etc/passwd": passwdFile} {
		p := filepath.Join(r, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

const users = "root:x:0:0::/root:/bin/sh\npostgres:x:70:70::/var/lib/postgresql:/bin/sh\n"

// pinOf is a pin of release for the files of root as they are now.
func pinOf(t *testing.T, root, release string) database.Pin {
	t.Helper()
	sum, err := database.FilesHash(root)
	if err != nil {
		t.Fatal(err)
	}
	return database.Pin{Release: release, Platform: "linux/amd64", Image: "postgres@sha256:x", Files: sum}
}

// A server starts as the image's postgres user, on its own files, with no network, a socket only, scram
// authentication and a fresh 256-bit password that the URL carries; its stop ends it, and the password file is gone.
func TestAServerIsTheRunsOwn(t *testing.T) {
	f := good()
	r := root(t, users)
	p := database.Postgres{Sandbox: f, Root: r, Pin: pinOf(t, r, "17.12")}
	dir := t.TempDir()
	srv, stop, err := p.Start(t.Context(), dir, "/judge/db")
	if err != nil {
		t.Fatal(err)
	}
	if err = stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = stop(t.Context()); err != nil {
		t.Fatalf("a second stop: %v", err)
	}
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	pw, _ := u.User.Password()
	if u.User.Username() != database.Login || len(pw) != 64 || pw != f.seenPW || u.Query().Get("host") != "/judge/db" || u.Host != "" {
		t.Fatalf("url %s (initdb saw %q)", srv.URL, f.seenPW)
	}
	if srv.Socket != filepath.Join(dir, "socket") {
		t.Fatalf("socket %s", srv.Socket)
	}
	if _, err = os.Stat(dir); !os.IsNotExist(err) {
		t.Fatalf("the server's directory is still there after its stop: %v", err)
	}
	checkSpecs(t, f, p.Root)
}

// checkSpecs holds that every program of the server ran on the image's files as its postgres user with no network,
// that initdb set scram authentication, and that the server listens on its socket only.
func checkSpecs(t *testing.T, f *fake, system string) {
	t.Helper()
	var server sandbox.Spec
	for _, s := range f.specs {
		if s.System != system || s.User != 70 || s.Network {
			t.Errorf("%s: system %q user %d network %v", s.Program, s.System, s.User, s.Network)
		}
		if strings.Contains(strings.Join(s.Args, " "), "--auth=scram-sha-256") && !strings.HasSuffix(s.Program, "/initdb") {
			t.Errorf("scram on %s", s.Program)
		}
		if s.Program == "/usr/local/bin/postgres" && len(s.Args) > 0 && s.Args[0] == "-D" {
			server = s
		}
	}
	args := strings.Join(server.Args, " ")
	if !strings.Contains(args, "listen_addresses= ") || !strings.Contains(args, "-k /judge/db") {
		t.Fatalf("the server listens beyond its socket: %s", args)
	}
	if !strings.Contains(strings.Join(f.specs[1].Args, " "), "--auth=scram-sha-256") {
		t.Fatalf("initdb: %q", f.specs[1].Args)
	}
}

// A machine without the pinned server's files, or with files other than the pinned image's, or another release, or an
// image with no postgres user, is refused before anything runs.
func TestTheServerMustBeThePinnedRelease(t *testing.T) {
	cases := map[string]struct {
		p    func(f *fake) database.Postgres
		want error
	}{
		"no files": {func(f *fake) database.Postgres {
			return database.Postgres{Sandbox: f, Pin: database.Pin{Release: "17.12"}}
		}, database.ErrUnavailable},
		"another release": {func(f *fake) database.Postgres {
			r := root(t, users)
			return database.Postgres{Sandbox: f, Root: r, Pin: pinOf(t, r, "17.13")}
		}, database.ErrVersion},
		"files that are not the pinned image's": {func(f *fake) database.Postgres {
			r := root(t, users)
			pin := pinOf(t, r, "17.12")
			if err := os.WriteFile(filepath.Join(r, "usr/local/bin/postgres"), []byte("another\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return database.Postgres{Sandbox: f, Root: r, Pin: pin}
		}, database.ErrVersion},
		"no postgres user": {func(f *fake) database.Postgres {
			r := root(t, "root:x:0:0::/root:/bin/sh\n")
			return database.Postgres{Sandbox: f, Root: r, Pin: pinOf(t, r, "17.12")}
		}, database.ErrUnavailable},
	}
	for name, c := range cases {
		f := good()
		if _, _, err := c.p(f).Start(t.Context(), t.TempDir(), "/judge/db"); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
}

// Every program of the server runs with the server's limits; a running server that goes past one ends, and its
// Running says so.
func TestAServerPastALimit(t *testing.T) {
	f := good()
	f.breach = make(chan string, 1)
	r := root(t, users)
	p := database.Postgres{Sandbox: f, Root: r, Pin: pinOf(t, r, "17.12")}
	srv, stop, err := p.Start(t.Context(), t.TempDir(), "/judge/db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { // the stop may report the limit again
		if err := stop(t.Context()); err != nil && !errors.Is(err, database.ErrServerLimit) {
			t.Error(err)
		}
	}()
	if srv.Running == nil {
		t.Fatal("the server has no Running")
	}
	if srv.Running.Err() != nil {
		t.Fatalf("the server ended before it went past a limit: %v", context.Cause(srv.Running))
	}
	f.breach <- sandbox.BreachMemory
	<-srv.Running.Done()
	if cause := context.Cause(srv.Running); !errors.Is(cause, database.ErrServerLimit) {
		t.Fatalf("the cause: %v", cause)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range f.specs {
		if s.Limits != database.Limits() {
			t.Errorf("%s ran with the limits %+v", s.Program, s.Limits)
		}
	}
}

// A server that goes past a limit while it starts is not started: Start says which limit, and nothing of it is left
// (its directory is gone, so its stop has run).
func TestAServerPastALimitWhileItStarts(t *testing.T) {
	f := good()
	f.breachAtStart = sandbox.BreachProcesses
	r := root(t, users)
	p := database.Postgres{Sandbox: f, Root: r, Pin: pinOf(t, r, "17.12")}
	dir := filepath.Join(t.TempDir(), "db")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, stop, err := p.Start(t.Context(), dir, "/judge/db"); !errors.Is(err, database.ErrServerLimit) || stop != nil {
		t.Fatalf("got %v (a stop: %v), want the limit and no server", err, stop != nil)
	}
	if _, err := os.Stat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the server's directory outlived a start that failed: %v", err)
	}
}

// A server whose initdb fails, or that never accepts connections, is not started: what it printed is in the error,
// and a server that was running is stopped.
func TestAServerThatDoesNotStart(t *testing.T) {
	cases := map[string]func(f *fake){
		"initdb fails":        func(f *fake) { f.answers["initdb"] = sandbox.Result{ExitCode: 1, Stderr: []byte("no space")} },
		"the server ends":     func(f *fake) { f.serverEnds = true },
		"the sandbox fails":   func(f *fake) { f.errs["initdb"] = sandbox.ErrSandbox },
		"version check fails": func(f *fake) { f.errs["postgres"] = sandbox.ErrSandbox },
	}
	for name, set := range cases {
		f := good()
		set(f)
		r := root(t, users)
		p := database.Postgres{Sandbox: f, Root: r, Pin: pinOf(t, r, "17.12")}
		if _, _, err := p.Start(t.Context(), t.TempDir(), "/judge/db"); err == nil {
			t.Errorf("%s: started", name)
		}
	}
}

// The pin is the line of the pin file for the platform; a line of another form is refused, not skipped.
func TestThePinIsTheLineOfThePlatform(t *testing.T) {
	sum := strings.Repeat("a", 64)
	pins := "# comment\n17.12 linux/arm64 postgres:17.12@sha256:b " + sum + "\n17.12 linux/amd64 postgres:17.12@sha256:a " + sum + "\n"
	pin, err := database.PinFor([]byte(pins), "linux/amd64")
	if err != nil || pin != (database.Pin{Release: "17.12", Platform: "linux/amd64", Image: "postgres:17.12@sha256:a", Files: sum}) {
		t.Fatalf("%+v %v", pin, err)
	}
	for name, text := range map[string]string{"no line": "# only\n", "another platform": "17.12 linux/s390x postgres@sha256:a " + sum + "\n",
		"a short line": "17.12 linux/amd64 postgres@sha256:a\n", "no digest": "17.12 linux/amd64 postgres:17.12 " + sum + "\n"} {
		if _, err := database.PinFor([]byte(text), "linux/amd64"); !errors.Is(err, database.ErrNoPin) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The files hash covers what the sandbox sees: a change under a system directory changes it, a change elsewhere in
// the image does not.
func TestTheFilesHashIsWhatTheSandboxSees(t *testing.T) {
	r := root(t, users)
	before, err := database.FilesHash(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(r, "var/lib"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(r, "var/lib/x"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if after, hashErr := database.FilesHash(r); hashErr != nil || after != before {
		t.Fatalf("a file outside the system directories changed the hash: %v", hashErr)
	}
	if err = os.Symlink("usr/bin", filepath.Join(r, "bin")); err != nil {
		t.Fatal(err)
	}
	if after, hashErr := database.FilesHash(r); hashErr != nil || after == before {
		t.Fatalf("a new link of a system directory left the hash as it was: %v", hashErr)
	}
}
