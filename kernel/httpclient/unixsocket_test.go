package httpclient_test

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

// socketServer serves handler on a unix socket in a fresh directory and returns the socket's path. The directory is short, since a
// unix socket's path has a length limit that a test's own temporary directory can exceed.
func socketServer(t *testing.T, handler http.Handler) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Error(rmErr)
		}
	})
	path := filepath.Join(dir, "s.sock")
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(handler)
	if closeErr := srv.Listener.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return path
}

// TestAUnixSocketServerAnswersGetAndPost checks that a client given WithUnixSocket reaches the server on the socket: a GET and a POST
// both arrive, and the server answers each with what it was asked for.
func TestAUnixSocketServerAnswersGetAndPost(t *testing.T) {
	path := socketServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The answers are fixed texts, chosen by the method and the path: no request data is written back.
		var answer string
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/ping":
			answer = "pong"
		case r.Method == http.MethodPost && r.URL.Path == "/v1/items":
			answer = "stored"
		default:
			answer = "unexpected"
		}
		w.Header().Set("Content-Type", "text/plain")
		if _, err := io.WriteString(w, answer); err != nil {
			t.Error(err)
		}
	}))
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(path))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(t.Context(), "http://engine/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	got, readErr := io.ReadAll(resp.Body)
	closeErr := resp.Body.Close()
	if joinErr := errors.Join(readErr, closeErr); joinErr != nil {
		t.Fatal(joinErr)
	}
	if string(got) != "pong" {
		t.Fatalf("GET answered %q", got)
	}
	resp, err = c.Post(t.Context(), "http://engine/v1/items", "text/plain", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	got, readErr = io.ReadAll(resp.Body)
	closeErr = resp.Body.Close()
	if joinErr := errors.Join(readErr, closeErr); joinErr != nil {
		t.Fatal(joinErr)
	}
	if string(got) != "stored" {
		t.Fatalf("POST answered %q", got)
	}
}

// TestAMissingUnixSocketIsRefused checks that a path with no socket behind it is an error, not a connection to anything else.
func TestAMissingUnixSocketIsRefused(t *testing.T) {
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(filepath.Join(t.TempDir(), "absent.sock")))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(t.Context(), "http://engine/v1/ping")
	if err == nil {
		closeErr := resp.Body.Close()
		t.Fatalf("a request to a missing socket succeeded (closing its answer: %v)", closeErr)
	}
}

// TestWithUnixSocketRefusesTCPAndHTTPS checks that a client given WithUnixSocket never makes a TCP connection or a TLS one: a request
// to an IP address, even one with a live server behind it, is refused, and so is an https request.
func TestWithUnixSocketRefusesTCPAndHTTPS(t *testing.T) {
	tcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, "tcp"); err != nil {
			t.Error(err)
		}
	}))
	t.Cleanup(tcp.Close)
	path := socketServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if _, err := io.WriteString(w, "socket"); err != nil {
			t.Error(err)
		}
	}))
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(path))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(t.Context(), tcp.URL)
	if resp != nil {
		t.Fatalf("a TCP address gave an answer (closing it: %v)", resp.Body.Close())
	}
	if !errors.Is(err, httpclient.ErrBlockedAddress) {
		t.Fatalf("a TCP address gave %v, want ErrBlockedAddress", err)
	}
	resp, err = c.Get(t.Context(), "https://engine/v1/ping")
	if resp != nil {
		t.Fatalf("an https request gave an answer (closing it: %v)", resp.Body.Close())
	}
	if !errors.Is(err, httpclient.ErrBlockedAddress) {
		t.Fatalf("an https request gave %v, want ErrBlockedAddress", err)
	}
}

// TestWithUnixSocketRefusesABadPathAndExtraRoots checks the option's own refusals: a path that is not absolute, and a combination
// with extra roots, since a socket has no TLS.
func TestWithUnixSocketRefusesABadPathAndExtraRoots(t *testing.T) {
	if _, err := httpclient.New(time.Minute, httpclient.WithUnixSocket("relative.sock")); !errors.Is(err, httpclient.ErrBadOption) {
		t.Fatalf("a relative path gave %v, want ErrBadOption", err)
	}
	roots := newAuthority(t, "socket test root").pemOf()
	_, err := httpclient.New(time.Minute, httpclient.WithUnixSocket("/run/x.sock"), httpclient.WithExtraRoots(roots))
	if !errors.Is(err, httpclient.ErrBadOption) {
		t.Fatalf("a socket client with extra roots gave %v, want ErrBadOption", err)
	}
}
