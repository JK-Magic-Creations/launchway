package testlib

import (
	"context"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// Transport is how a client reaches the server: over TCP or over a Unix socket.
type Transport string

// The transports a test can ask for.
const (
	TCP    Transport = "tcp"
	Socket Transport = "socket"
)

// Transports are both transports, for a test that must hold over either.
func Transports() []Transport { return []Transport{TCP, Socket} }

// Over returns an address of the same database as appURL reached over transport. Where the server is not reached
// that way, the address is that of a relay the test runs: it passes the bytes through, and when one side closes it
// closes the other, so the client sees what a server on that transport would show it (a server that ends a session
// over a socket makes the client's next write fail at once; over TCP the write still succeeds). The relay ends with
// the test.
func Over(t testing.TB, appURL string, transport Transport) string {
	t.Helper()
	cfg, err := pgconn.ParseConfig(appURL)
	if err != nil {
		t.Fatalf("testlib: the address: %v", err)
	}
	socket := strings.HasPrefix(cfg.Host, "/")
	if socket == (transport == Socket) {
		return appURL
	}
	target, network := net.JoinHostPort(cfg.Host, strconv.Itoa(int(cfg.Port))), "tcp"
	if socket {
		target, network = filepath.Join(cfg.Host, ".s.PGSQL."+strconv.Itoa(int(cfg.Port))), "unix"
	}
	u, err := url.Parse(appURL)
	if err != nil {
		t.Fatalf("testlib: the address: %v", err)
	}
	q := u.Query()
	q.Del("host")
	q.Del("port")
	var ln net.Listener
	if transport == Socket {
		dir, dirErr := os.MkdirTemp("", "pg")
		if dirErr != nil {
			t.Fatal(dirErr)
		}
		t.Cleanup(func() {
			if rmErr := os.RemoveAll(dir); rmErr != nil {
				t.Error(rmErr)
			}
		})
		ln, err = (&net.ListenConfig{}).Listen(t.Context(), "unix", filepath.Join(dir, ".s.PGSQL.5432"))
		u.Host = ""
		q.Set("host", dir)
		q.Set("port", "5432")
	} else {
		ln, err = (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
		if err == nil {
			u.Host = ln.Addr().String()
		}
	}
	if err != nil {
		t.Fatalf("testlib: the relay: %v", err)
	}
	u.User = url.UserPassword(cfg.User, cfg.Password)
	u.RawQuery = q.Encode()
	relay(t, ln, network, target)
	return u.String()
}

// relay accepts connections on ln and joins each to a new connection to target, until the test ends.
func relay(t testing.TB, ln net.Listener, network, target string) {
	t.Helper()
	var mu sync.Mutex
	var open []net.Conn
	var tasks []*spawn.Task
	keep := func(task *spawn.Task, c ...net.Conn) {
		mu.Lock()
		defer mu.Unlock()
		open = append(open, c...)
		if task != nil {
			tasks = append(tasks, task)
		}
	}
	accept := spawn.Go(t.Context(), "relay", func(ctx context.Context) error {
		for {
			client, err := ln.Accept()
			if err != nil {
				return closed(err) // the listener was closed: the test has ended
			}
			server, err := (&net.Dialer{}).DialContext(ctx, network, target)
			if err != nil {
				return errors.Join(err, client.Close())
			}
			keep(nil, client, server)
			for _, pair := range [][2]net.Conn{{server, client}, {client, server}} {
				keep(spawn.Go(ctx, "relay copy", func(context.Context) error {
					_, copyErr := io.Copy(pair[1], pair[0])
					// One side ended: close both, as the end of a connection is seen by its peer. Either may be closed
					// already, by the copy the other way.
					return errors.Join(closed(copyErr), closed(pair[0].Close()), closed(pair[1].Close()))
				}))
			}
		}
	})
	t.Cleanup(func() {
		ctx, cancel := cleanup.Context()
		defer cancel()
		err := errors.Join(ln.Close(), accept.Wait(ctx))
		mu.Lock()
		for _, c := range open {
			err = errors.Join(err, closed(c.Close()))
		}
		waiting := tasks
		mu.Unlock()
		for _, task := range waiting {
			err = errors.Join(err, task.Wait(ctx))
		}
		if err != nil {
			t.Errorf("testlib: the relay: %v", err)
		}
	})
}

// closed is the error of a copy or a Close, with the end of a connection (closed already, or by its peer) being no
// error: ends are what the relay passes on.
func closed(err error) error {
	if errors.Is(err, net.ErrClosed) || errors.Is(err, syscall.EPIPE) || errors.Is(err, syscall.ECONNRESET) {
		return nil
	}
	return err
}
