package database

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// Image is the PostgreSQL image of the judge's servers, pinned by digest. The judge never fetches it: the machine
// that runs the judge must hold it already.
const Image = "docker.io/library/postgres:17.12-alpine3.23@sha256:57a828ad76b719bbed499fc30f71754bbe37d78c8c4c990a1a2096380b8d7ca5"

// Login is the name of the superuser of a run's server; its password is drawn at random for each run.
const Login = "judge"

// ErrUnavailable is a machine where the judge cannot start a server of its own.
var ErrUnavailable = errors.New("the judge starts a PostgreSQL server of its own for each run with podman: the " +
	"pipeline image must contain podman, able to run rootless containers, and hold the image " + Image)

// ErrStart is a server that did not start.
var ErrStart = errors.New("the run's database server did not start")

// The paths inside the server's containers.
const (
	dataIn     = "/judge-data"
	passwordIn = "/judge-pw"
	socketIn   = "/judge-db"
)

// Podman starts each server as a rootless container with no network, running as the judge's own user.
type Podman struct {
	// Program is the podman program: a path, or a name looked up on the judge's search path.
	Program string
	// Env is the environment of podman (its search path, home and runtime directory).
	Env []string
}

// Probe checks that podman is there and holds the image; any failure is ErrUnavailable.
func (p Podman) Probe(ctx context.Context) error {
	if _, err := p.podman(ctx, "image", "exists", Image); err != nil {
		return errors.Join(ErrUnavailable, err)
	}
	return nil
}

// HostEnv is the environment rootless podman needs: a search path, the user's home (which holds its image store) and
// the user's runtime directory.
func HostEnv() ([]string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	env := []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + home}
	if run := "/run/user/" + strconv.Itoa(os.Getuid()); isDir(run) {
		env = append(env, "XDG_RUNTIME_DIR="+run)
	}
	return env, nil
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func (p Podman) podman(ctx context.Context, args ...string) (proc.Result, error) {
	return proc.Run(ctx, proc.Command{Program: p.Program, Args: args, Env: p.Env, Timeout: proc.MaxTimeout})
}

// password draws a password of 256 random bits.
func password() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Start starts a server whose data, password file and socket live under dir, a new directory of the run. The URL
// names the socket directory as socketInside, where the judge mounts Server.Socket into each gate.
func (p Podman) Start(ctx context.Context, dir, socketInside string) (Server, func(context.Context) error, error) {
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
	if err = os.WriteFile(filepath.Join(pwDir, "pw"), []byte(pw+"\n"), 0o600); err != nil {
		return Server{}, nil, err
	}
	name, err := password()
	if err != nil {
		return Server{}, nil, err
	}
	name = "judge-db-" + name[:16]
	stop := p.stopper(name, pwDir)
	if err = p.run(ctx, name, data, pwDir, sock); err != nil {
		return Server{}, nil, errors.Join(err, stop(ctx))
	}
	port, err := p.port(ctx, name)
	if err != nil {
		return Server{}, nil, errors.Join(err, stop(ctx))
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(Login, pw), Path: "/postgres",
		RawQuery: url.Values{"host": {socketInside}, "sslmode": {"disable"}}.Encode()}
	tcp := url.URL{Scheme: "postgres", User: url.UserPassword(Login, pw), Host: port, Path: "/postgres", RawQuery: "sslmode=disable"}
	return Server{Socket: sock, URL: u.String(), TCP: tcp.String()}, stop, nil
}

// user is the judge's own user and group, which the server runs as, so that every file it writes is the judge's.
func user() string { return strconv.Itoa(os.Getuid()) + ":" + strconv.Itoa(os.Getgid()) }

// run makes the data directory with initdb, starts the server detached, and waits until it accepts connections.
func (p Podman) run(ctx context.Context, name, data, pwDir, sock string) error {
	common := []string{"--pull=never", "--network=none", "--userns=keep-id", "--user", user(), "-v", data + ":" + dataIn + ":Z"}
	initdb := append(append([]string{"run", "--rm"}, common...), "-v", pwDir+":"+passwordIn+":ro,Z", "--entrypoint", "initdb", Image,
		"-D", dataIn+"/pg", "-U", Login, "--pwfile="+passwordIn+"/pw", "--auth=scram-sha-256")
	if res, err := p.podman(ctx, initdb...); err != nil {
		return fmt.Errorf("%w: initdb: %s: %w", ErrStart, strings.TrimSpace(string(res.Stderr)), err)
	}
	if err := allowLogins(data); err != nil {
		return err
	}
	// The server has a port on the judge's loopback interface only (podman's own network, published to 127.0.0.1).
	server := []string{"run", "-d", "--rm", "--name", name, "-p", "127.0.0.1::5432", "--pull=never", "--userns=keep-id", "--user", user(),
		"-v", data + ":" + dataIn + ":Z", "-v", sock + ":" + socketIn + ":Z",
		"--health-cmd", "pg_isready -h " + socketIn + " -U " + Login, "--health-interval", "1s", "--health-retries", "600",
		"--entrypoint", "postgres", Image,
		"-D", dataIn + "/pg", "-k", socketIn, "-c", "listen_addresses=*", "-c", "fsync=off", "-c", "max_connections=500"}
	if res, err := p.podman(ctx, server...); err != nil {
		return fmt.Errorf("%w: %s: %w", ErrStart, strings.TrimSpace(string(res.Stderr)), err)
	}
	if res, err := p.podman(ctx, "wait", "--condition", "healthy", name); err != nil {
		return fmt.Errorf("%w: it never became ready: %s: %w", ErrStart, strings.TrimSpace(string(res.Stderr)), err)
	}
	return nil
}

// allowLogins lets every role in with its password, over the socket and the published port: the tests make roles of
// their own. No role gets in without a password.
func allowLogins(data string) error {
	root, err := os.OpenRoot(data)
	if err != nil {
		return err
	}
	return errors.Join(root.WriteFile("pg/pg_hba.conf", []byte("local all all scram-sha-256\nhost all all all scram-sha-256\n"), 0o600), root.Close())
}

// port is the loopback address the server's port is published on.
func (p Podman) port(ctx context.Context, name string) (string, error) {
	res, err := p.podman(ctx, "port", name, "5432/tcp")
	if err != nil {
		return "", fmt.Errorf("%w: no published port: %w", ErrStart, err)
	}
	addr := strings.TrimSpace(strings.SplitN(string(res.Stdout), "\n", 2)[0])
	if !strings.HasPrefix(addr, "127.0.0.1:") {
		return "", fmt.Errorf("%w: the port is published on %q, not the loopback interface", ErrStart, addr)
	}
	return addr, nil
}

// stopper removes the container and the password file; the second and later calls do nothing.
func (p Podman) stopper(name, pwDir string) func(context.Context) error {
	var once sync.Once
	var err error
	return func(ctx context.Context) error {
		once.Do(func() {
			_, rmErr := p.podman(ctx, "rm", "--force", "--time", "0", "--ignore", name)
			err = errors.Join(rmErr, os.RemoveAll(pwDir))
		})
		return err
	}
}
