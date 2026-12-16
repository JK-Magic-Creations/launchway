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
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(handler)
	_ = srv.Listener.Close()
	srv.Listener = l
	srv.Start()
	t.Cleanup(srv.Close)
	return path
}

// TestAUnixSocketServerAnswersGetAndPost checks that a client given WithUnixSocket reaches the server on the socket: a GET and a POST
// both arrive and their bodies come back.
func TestAUnixSocketServerAnswersGetAndPost(t *testing.T) {
	path := socketServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(r.Method + " " + r.URL.Path + " " + string(body)))
	}))
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(path))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Get(t.Context(), "http://engine/v1/ping")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(got) != "GET /v1/ping " {
		t.Fatalf("GET answered %q", got)
	}
	resp, err = c.Post(t.Context(), "http://engine/v1/items", "text/plain", strings.NewReader("payload"))
	if err != nil {
		t.Fatal(err)
	}
	got, _ = io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if string(got) != "POST /v1/items payload" {
		t.Fatalf("POST answered %q", got)
	}
}

// TestAMissingUnixSocketIsRefused checks that a path with no socket behind it is an error, not a connection to anything else.
func TestAMissingUnixSocketIsRefused(t *testing.T) {
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(filepath.Join(t.TempDir(), "absent.sock")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Get(t.Context(), "http://engine/v1/ping"); err == nil {
		t.Fatal("a request to a missing socket succeeded")
	}
}

// TestWithUnixSocketRefusesTCPAndHTTPS checks that a client given WithUnixSocket never makes a TCP connection or a TLS one: a request
// to an IP address, even one with a live server behind it, is refused, and so is an https request.
func TestWithUnixSocketRefusesTCPAndHTTPS(t *testing.T) {
	tcp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("tcp"))
	}))
	t.Cleanup(tcp.Close)
	path := socketServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("socket"))
	}))
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(path))
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Get(t.Context(), tcp.URL)
	if !errors.Is(err, httpclient.ErrBlockedAddress) {
		t.Fatalf("a TCP address gave %v, want ErrBlockedAddress", err)
	}
	_, err = c.Get(t.Context(), "https://engine/v1/ping")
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
