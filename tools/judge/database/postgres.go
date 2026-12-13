package database

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/toolchain"
)

// Login is the server's superuser, the login every gate of the run uses.
const Login = "judge"

// ErrUnavailable is a machine where the judge cannot start the pinned server.
var ErrUnavailable = errors.New("the judge runs the pinned PostgreSQL server as a process of its own, from the files of " +
	"the pinned image: give their directory with -postgres; the pipeline image must contain them")

// ErrVersion is a server whose files are not those of the pinned image, or whose programs are not the pinned release.
var ErrVersion = errors.New("the PostgreSQL files are not those of the pinned image")

// ErrServerLimit is a server that went past one of its limits and was ended.
var ErrServerLimit = errors.New("the run's database server went past its limit and was ended")

// Limits are the limits of the server and its programs: 4 GiB of memory, which holds its data directory too (a
// tmpfs, as every place a sandbox writes), and 1024 tasks. Its inodes count against the gate that runs beside it,
// whose tests ask for what the server does.
func Limits() sandbox.Limits { return sandbox.Limits{Memory: 4 << 30, Processes: 1024} }

// ErrStart is a server that did not start.
var ErrStart = errors.New("the run's database server did not start")

// The paths inside the server's sandboxes, and where the programs are in the image's files.
const (
	dataIn   = "/judge/pgdata"
	initIn   = "/judge/pginit"
	socketIn = "/judge/db"
	programs = "/usr/local/bin/"
)

// setupTimeout bounds a step of starting a server: initdb, and the wait until it accepts connections.
const setupTimeout = 10 * time.Minute

// Postgres starts each server as a process in a sandbox on the files of the pinned image.
type Postgres struct {
	// Sandbox runs the server's programs.
	Sandbox sandbox.Sandbox
	// Root is the pinned image's root file system; its programs are in usr/local/bin.
	Root string
	// Pin is the judged tree's pin, read from Git: the files must have its hash, and the programs report its release.
	Pin Pin
	// uid is the id of the image's postgres user, which the server's programs run as (they refuse an unknown user).
	uid int
}

// user finds the image's postgres user in its /etc/passwd.
func user(root string) (int, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return 0, err
	}
	b, err := r.ReadFile("etc/passwd")
	err = errors.Join(err, r.Close())
	if err != nil {
		return 0, err
	}
	for line := range strings.Lines(string(b)) {
		f := strings.Split(line, ":")
		if len(f) > 2 && f[0] == "postgres" {
			if id, err := strconv.Atoi(f[2]); err == nil && id > 0 {
				return id, nil
			}
		}
	}
	return 0, errors.New("the image has no postgres user")
}

// Pin is one line of the pin file: the server's release, the platform, the image the pipeline's test service runs (by
// digest), and the hash of that image's files as the server's sandbox sees them (FilesHash).
type Pin struct {
	Release  string
	Platform string
	Image    string
	Files    string
}

// PinFile is the file of the judged tree that pins the run's database server.
const PinFile = "tools/postgres.pins"

// ErrNoPin is a pin file with no line for the platform, or a line that is not of the pin's form.
var ErrNoPin = errors.New(PinFile + " pins no PostgreSQL server for this platform")

// PinFor reads the line of the pin file for the platform ("linux/amd64"); lines that start with # are comments.
func PinFor(pins []byte, platform string) (Pin, error) {
	for line := range strings.Lines(string(pins)) {
		f := strings.Fields(line)
		if len(f) == 0 || strings.HasPrefix(f[0], "#") {
			continue
		}
		if len(f) != 4 || !strings.Contains(f[2], "@sha256:") || len(f[3]) != 64 {
			return Pin{}, fmt.Errorf("%w: the line %q is not: release platform image@sha256:digest files-hash", ErrNoPin, strings.TrimSpace(line))
		}
		if f[1] == platform {
			return Pin{Release: f[0], Platform: f[1], Image: f[2], Files: f[3]}, nil
		}
	}
	return Pin{}, fmt.Errorf("%w (%s)", ErrNoPin, platform)
}

// FilesHash is the hash of what a sandbox whose System is root sees of it: for each system directory, its tree hash
// (the content of every file and the target of every link, as the toolchain pin is computed), or the target of a
// link in its place. Modes and owners are not part of it.
func FilesHash(root string) (string, error) {
	var lines []string
	for _, d := range sandbox.SystemDirs() {
		p := filepath.Join(root, d)
		info, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return "", err
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return "", err
			}
			lines = append(lines, d+" -> "+target)
		case info.IsDir():
			sum, err := toolchain.TreeHash(p)
			if err != nil {
				return "", err
			}
			lines = append(lines, d+" "+sum)
		}
	}
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

func (p Postgres) spec(program string, args []string, mounts []sandbox.Mount, timeout time.Duration) sandbox.Spec {
	return sandbox.Spec{Program: programs + program, Args: args, System: p.Root, User: p.uid, Dir: "/", Mounts: mounts, Timeout: timeout,
		Env: []string{"PATH=/usr/local/bin:/usr/bin:/bin", "LC_ALL=C", "HOME=" + dataIn}, Limits: Limits()}
}

// Check requires the files of the pinned image (their hash) and runs the server's programs once to require the pinned
// release.
func (p Postgres) Check(ctx context.Context) error {
	if _, err := os.Stat(filepath.Join(p.Root, programs, "postgres")); p.Root == "" || err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	uid, err := user(p.Root)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	p.uid = uid
	sum, err := FilesHash(p.Root)
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	if sum != p.Pin.Files {
		return fmt.Errorf("%w: the files under %s hash to %s, the pin of %s to %s", ErrVersion, p.Root, sum, p.Pin.Image, p.Pin.Files)
	}
	res, err := p.Sandbox.Run(ctx, p.spec("postgres", []string{"--version"}, nil, setupTimeout))
	if err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	got := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(res.Stdout)), "postgres (PostgreSQL)"))
	if res.ExitCode != 0 || got != p.Pin.Release {
		return fmt.Errorf("%w: they report %q, the pin is %s", ErrVersion, strings.TrimSpace(string(res.Stdout)), p.Pin.Release)
	}
	return nil
}

func password() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Start makes a data directory under dir, starts the server, and waits until it accepts connections. The URL names
// the socket directory as socketInside, where the judge mounts Server.Socket into the gates.
func (p Postgres) Start(ctx context.Context, dir, socketInside string) (Server, func(context.Context) error, error) {
	if err := p.Check(ctx); err != nil {
		return Server{}, nil, err
	}
	uid, err := user(p.Root)
	if err != nil {
		return Server{}, nil, err
	}
	p.uid = uid
	pw, err := password()
	if err != nil {
		return Server{}, nil, err
	}
	data, pwDir, sock := filepath.Join(dir, "data"), filepath.Join(dir, "pw"), filepath.Join(dir, "socket")
	for _, d := range []string{data, pwDir, sock} {
		if err = os.Mkdir(d, 0o700); err != nil {
			return Server{}, nil, err
		}
	}
	if err = p.initdb(ctx, data, pwDir, pw); err != nil {
		return Server{}, nil, err
	}
	stop, running := p.serve(ctx, dir, data, sock)
	if err = ready(running, data); err != nil {
		return Server{}, nil, errors.Join(err, stop(ctx))
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(Login, pw), Path: "/postgres",
		RawQuery: url.Values{"host": {socketInside}, "sslmode": {"disable"}}.Encode()}
	return Server{Socket: sock, URL: u.String(), Running: running}, stop, nil
}

// initdb makes the data directory with scram authentication for every role, and removes the password file after.
func (p Postgres) initdb(ctx context.Context, data, pwDir, pw string) error {
	if err := os.WriteFile(filepath.Join(pwDir, "pw"), []byte(pw+"\n"), 0o600); err != nil {
		return err
	}
	mounts := []sandbox.Mount{{Source: data, Target: dataIn, Access: sandbox.Writable}, {Source: pwDir, Target: initIn, Access: sandbox.ReadOnly}}
	res, err := p.Sandbox.Run(ctx, p.spec("initdb", []string{"-D", dataIn, "-U", Login, "--pwfile=" + initIn + "/pw", "--auth=scram-sha-256",
		"--encoding=UTF8", "--locale=en_US.utf8"}, mounts, setupTimeout))
	err = errors.Join(err, os.RemoveAll(pwDir))
	if err == nil && res.ExitCode != 0 {
		err = fmt.Errorf("%w: initdb: %s", ErrStart, strings.TrimSpace(string(res.Stderr)))
	}
	return err
}

// serve starts the server in the background, under the long deadline of a sandbox: it listens on the socket only,
// and names itself (cluster_name) after the run's directory, so that its processes can be told apart. The returned
// Its log goes to files in its data directory, not to the judge's memory. The returned
// stop ends its sandbox (and with it every process of the server), waits until it has ended, and removes dir. The
// returned context ends when the server does.
func (p Postgres) serve(ctx context.Context, dir, data, sock string) (func(context.Context) error, context.Context) {
	serverCtx, cancel := context.WithCancel(ctx)
	running, ended := context.WithCancelCause(ctx)
	mounts := []sandbox.Mount{{Source: data, Target: dataIn, Access: sandbox.Writable}, {Source: sock, Target: socketIn, Access: sandbox.Writable}}
	args := append([]string{"-D", dataIn, "-k", socketIn, "-c", "listen_addresses=", "-c", "cluster_name=" + filepath.Base(dir),
		"-c", "dynamic_shared_memory_type=mmap", "-c", "logging_collector=on", "-c", "log_directory=log"}, serverSettings()...)
	spec := p.spec("postgres", args, mounts, proc.LongMaxTimeout)
	task := spawn.Go(serverCtx, "database server", func(ctx context.Context) error {
		res, err := p.Sandbox.Run(ctx, spec)
		if res.Breach != "" {
			ended(fmt.Errorf("%w: it went past its %s limit", ErrServerLimit, res.Breach))
			return err
		}
		ended(fmt.Errorf("%w: the server ended: %s", ErrStart, strings.TrimSpace(string(res.Stderr))))
		return err
	})
	var once sync.Once
	var stopErr error
	return func(waitCtx context.Context) error {
		once.Do(func() {
			cancel()
			if err := task.Wait(waitCtx); err != nil && !errors.Is(err, context.Canceled) {
				stopErr = err
			}
			stopErr = errors.Join(stopErr, sandbox.RemoveAll(dir))
		})
		return stopErr
	}, running
}

// serverSettings are the settings of the pipeline's test service (.launchway/pipeline.yaml), so that the tests meet
// the server they meet there: a server for tests, which never needs to survive a crash.
func serverSettings() []string {
	return []string{"-c", "max_connections=500", "-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off",
		"-c", "shared_buffers=256MB"}
}

// statusLine is the line of postmaster.pid where the server writes its state; "ready" once it accepts connections.
const statusLine = 7

// ready waits until the server says, in postmaster.pid in its data directory, that it accepts connections: the judge
// is told of each write to the directory (inotify) and reads the file again. It stops when the server ends (running
// ends) or setupTimeout passes.
func ready(running context.Context, data string) (err error) {
	ctx, cancel := context.WithTimeout(running, setupTimeout)
	defer cancel()
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		return err
	}
	events := os.NewFile(uintptr(fd), "inotify")
	if _, err = syscall.InotifyAddWatch(fd, data, syscall.IN_CLOSE_WRITE|syscall.IN_MODIFY|syscall.IN_MOVED_TO|syscall.IN_CREATE); err != nil {
		return errors.Join(err, events.Close())
	}
	// The read below returns when the file is closed: at the end of ctx.
	closer := spawn.Go(ctx, "close the server's events", func(ctx context.Context) error {
		<-ctx.Done()
		return events.Close()
	})
	defer func() {
		cancel()
		if waitErr := closer.Wait(running); waitErr != nil && running.Err() == nil {
			err = errors.Join(err, waitErr)
		}
	}()
	buf := make([]byte, 4096)
	for {
		if isReady(data) {
			return nil
		}
		if _, readErr := events.Read(buf); readErr != nil {
			if cause := context.Cause(running); running.Err() != nil && cause != nil {
				return cause
			}
			return fmt.Errorf("%w: it never accepted connections: %w", ErrStart, errors.Join(ctx.Err(), readErr))
		}
	}
}

// isReady says whether the server's postmaster.pid says ready.
func isReady(data string) bool {
	r, err := os.OpenRoot(data)
	if err != nil {
		return false
	}
	b, err := r.ReadFile("postmaster.pid")
	if err = errors.Join(err, r.Close()); err != nil {
		return false
	}
	lines := strings.Split(string(b), "\n")
	return len(lines) > statusLine && strings.TrimSpace(lines[statusLine]) == "ready"
}
