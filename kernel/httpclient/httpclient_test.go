package httpclient_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
)

var errNoNo = errors.New("no")

// loopback lets a client reach the test servers, which listen on the loopback address.
func loopback() httpclient.Option {
	return httpclient.WithAllowedRange(httpclient.Range{Name: "test servers", Prefix: netip.MustParsePrefix("127.0.0.0/8")})
}

func newClient(t *testing.T, timeout time.Duration, opts ...httpclient.Option) *httpclient.Client {
	t.Helper()
	c, err := httpclient.New(timeout, append([]httpclient.Option{loopback()}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// expect is a server that checks the request it gets and answers "ok".
func expect(t *testing.T, method, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, err := io.ReadAll(r.Body)
		if err != nil || r.Method != method || string(got) != body {
			t.Errorf("server got %s %q (%v), want %s %q", r.Method, got, err, method, body)
		}
		if _, err := io.WriteString(w, "ok"); err != nil {
			t.Errorf("write: %v", err)
		}
	})
}

func closeBody(t *testing.T, resp *http.Response) {
	t.Helper()
	if err := resp.Body.Close(); err != nil {
		t.Error(err)
	}
}

func TestGetAndPost(t *testing.T) {
	c := newClient(t, time.Minute)
	get := httptest.NewServer(expect(t, http.MethodGet, ""))
	defer get.Close()
	resp, err := c.Get(t.Context(), get.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got, readErr := io.ReadAll(resp.Body); readErr != nil || string(got) != "ok" {
		t.Fatalf("got %q, %v", got, readErr)
	}
	closeBody(t, resp)
	post := httptest.NewServer(expect(t, http.MethodPost, "hi"))
	defer post.Close()
	resp, err = c.Post(t.Context(), post.URL, "text/plain", strings.NewReader("hi"))
	if err != nil {
		t.Fatal(err)
	}
	closeBody(t, resp)
}

func TestNewRefusesABadTimeout(t *testing.T) {
	if _, err := httpclient.New(0); !errors.Is(err, httpclient.ErrNoTimeout) {
		t.Fatalf("got %v", err)
	}
	if _, err := httpclient.New(httpclient.MaxTimeout + time.Second); !errors.Is(err, httpclient.ErrTimeoutTooLong) {
		t.Fatalf("got %v", err)
	}
	if _, err := httpclient.New(httpclient.MaxTimeout); err != nil {
		t.Fatalf("the maximum itself was refused: %v", err)
	}
}

func TestNewRefusesABadOption(t *testing.T) {
	bad := map[string]httpclient.Option{
		"a range with no name":   httpclient.WithAllowedRange(httpclient.Range{Prefix: netip.MustParsePrefix("10.0.0.0/8")}),
		"a range with no prefix": httpclient.WithAllowedRange(httpclient.Range{Name: "x"}),
		"a nil guard":            httpclient.WithGuard(nil),
		"negative redirects":     httpclient.WithMaxRedirects(-1),
		"too many redirects":     httpclient.WithMaxRedirects(httpclient.MaxRedirects + 1),
		"an empty host":          httpclient.WithRedirectHosts("a", ""),
	}
	for name, opt := range bad {
		if _, err := httpclient.New(time.Second, opt); !errors.Is(err, httpclient.ErrBadOption) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestASlowServerIsCutOff(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	c := newClient(t, 50*time.Millisecond)
	resp, err := c.Get(t.Context(), srv.URL)
	if err == nil {
		closeBody(t, resp)
		t.Fatal("a server that never answers was waited for")
	}
}

func TestBadURLsAreRefused(t *testing.T) {
	c := newClient(t, time.Second)
	resp, err := c.Get(t.Context(), "://bad")
	if err == nil {
		t.Error("a bad get url was accepted")
		closeBody(t, resp)
	}
	resp, err = c.Post(t.Context(), "://bad", "x", nil)
	if err == nil {
		t.Error("a bad post url was accepted")
		closeBody(t, resp)
	}
}

func TestTheLoopbackAddressIsRefusedUnlessARangeAllowsIt(t *testing.T) {
	srv := httptest.NewServer(expect(t, http.MethodGet, ""))
	defer srv.Close()
	plain, err := httpclient.New(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := plain.Get(t.Context(), srv.URL)
	if err == nil {
		closeBody(t, resp)
		t.Fatal("a connection to the loopback address was made")
	}
	if !errors.Is(err, httpclient.ErrBlockedAddress) {
		t.Fatalf("got %v, want a blocked address", err)
	}
}

func TestAGuardCanRefuseWhatARangeAllows(t *testing.T) {
	srv := httptest.NewServer(expect(t, http.MethodGet, ""))
	defer srv.Close()
	c := newClient(t, time.Second, httpclient.WithGuard(func(netip.Addr) error { return errNoNo }))
	resp, err := c.Get(t.Context(), srv.URL)
	if err == nil {
		closeBody(t, resp)
		t.Fatal("a guard that refuses was not asked")
	}
	if !errors.Is(err, httpclient.ErrBlockedAddress) || !errors.Is(err, errNoNo) {
		t.Fatalf("got %v", err)
	}
}

func TestRedirectsStayOnTheHostAndAreBounded(t *testing.T) {
	var self *httptest.Server
	self = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/elsewhere":
			http.Redirect(w, r, strings.Replace(self.URL, "127.0.0.1", "localhost", 1)+"/end", http.StatusFound)
		case "/once":
			http.Redirect(w, r, "/end", http.StatusFound)
		default:
			if _, err := io.WriteString(w, "end"); err != nil {
				t.Error(err)
			}
		}
	}))
	defer self.Close()
	c := newClient(t, time.Minute)
	for path, want := range map[string]error{"/loop": httpclient.ErrRedirect, "/elsewhere": httpclient.ErrRedirect, "/once": nil} {
		resp, err := c.Get(t.Context(), self.URL+path)
		if resp != nil {
			closeBody(t, resp)
		}
		if want == nil && err != nil || want != nil && !errors.Is(err, want) {
			t.Errorf("%s: got %v, want %v", path, err, want)
		}
	}
	named := newClient(t, time.Minute, httpclient.WithRedirectHosts("localhost"))
	resp, err := named.Get(t.Context(), self.URL+"/elsewhere")
	if err != nil {
		t.Fatalf("a redirect to a named host was refused: %v", err)
	}
	closeBody(t, resp)
	none := newClient(t, time.Minute, httpclient.WithMaxRedirects(0))
	if resp, err = none.Get(t.Context(), self.URL+"/once"); err == nil {
		closeBody(t, resp)
		t.Fatal("a redirect was followed with none allowed")
	}
}

func TestTheClientForLibrariesHasTheSameGuard(t *testing.T) {
	srv := httptest.NewServer(expect(t, http.MethodGet, ""))
	defer srv.Close()
	plain, err := httpclient.New(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL, http.NoBody)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := plain.HTTPClient().Do(req)
	if err == nil {
		closeBody(t, resp)
		t.Fatal("the client handed to a library skipped the guard")
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{
		"Blocked", "CellPeers", "Client", "Client.Do", "Client.Get", "Client.HTTPClient", "Client.Post", "ErrBadOption", "ErrBlockedAddress", "ErrNoTimeout",
		"Discarded", "ErrRedirect", "ErrTimeoutTooLong", "Everywhere", "Guard", "HoldsThisMachine", "Inside", "InstanceIdentity", "LocalNetworks", "MetadataAddresses", "Only", "PodIdentityAddresses", "ResolvesNamesToo", "MaxRedirects", "MaxTimeout", "New", "Option", "Range", "Range.Name", "Range.Prefix",
		"WithAllowedRange", "WithExpectContinue", "WithExtraRoots", "WithGuard", "WithMaxRedirects", "WithPeer", "WithRedirectHosts", "WithStreams", "WithUnixSocket",
	})
}

// slowSocket is a server on a unix socket that answers in two halves, the second after three times the limit, and never at /silent.
func slowSocket(t *testing.T, limit time.Duration) string {
	t.Helper()
	// A unix socket's path is short, which a test's temporary directory may not be.
	dir, err := os.MkdirTemp("", "hc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rerr := os.RemoveAll(dir); rerr != nil {
			t.Error(rerr)
		}
	})
	socket := filepath.Join(dir, "s")
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/silent" {
			<-r.Context().Done()
			return
		}
		_, werr := io.WriteString(w, "first,")
		if ferr := errors.Join(werr, http.NewResponseController(w).Flush()); ferr != nil {
			t.Error(ferr)
		}
		later, stop := context.WithTimeout(r.Context(), 3*limit)
		defer stop()
		<-later.Done()
		// A client that ends the request at its timeout has gone by now, and the write may say so.
		if _, lerr := io.WriteString(w, "last"); lerr != nil && r.Context().Err() == nil {
			t.Error(lerr)
		}
	}))
	s.Listener = l
	s.Start()
	t.Cleanup(s.Close)
	return socket
}

// readAll gives the whole body of an answer.
func readAll(ctx context.Context, c *httpclient.Client, path string) (string, error) {
	res, err := c.Get(ctx, "http://socket"+path)
	if err != nil {
		return "", err
	}
	body, err := io.ReadAll(res.Body)
	return string(body), errors.Join(err, res.Body.Close())
}

// A client that streams lets a body outlast its timeout, over a unix socket alone and with a context that ends; every other client
// still ends the whole request at its timeout, and the headers are bounded for both.
func TestOnlyAClientThatStreamsLetsABodyOutlastTheTimeout(t *testing.T) {
	if _, err := httpclient.New(time.Second, httpclient.WithStreams()); !errors.Is(err, httpclient.ErrBadOption) {
		t.Fatalf("a client of the network was let stream: %v", err)
	}
	const limit = 200 * time.Millisecond
	socket := slowSocket(t, limit)
	plain, err := httpclient.New(limit, httpclient.WithUnixSocket(socket))
	if err != nil {
		t.Fatal(err)
	}
	streaming, err := httpclient.New(limit, httpclient.WithUnixSocket(socket), httpclient.WithStreams())
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	if body, err := readAll(ctx, streaming, "/"); err != nil || body != "first,last" {
		t.Errorf("a stream: %q, %v", body, err)
	}
	if body, err := readAll(ctx, plain, "/"); err == nil {
		t.Errorf("a client that does not stream read past its timeout: %q", body)
	}
	for name, c := range map[string]*httpclient.Client{"plain": plain, "streaming": streaming} {
		if _, err := readAll(ctx, c, "/silent"); err == nil {
			t.Errorf("%s: an answer with no headers was waited for", name)
		}
	}
	if _, err := readAll(context.Background(), streaming, "/"); !errors.Is(err, httpclient.ErrBadOption) {
		t.Errorf("a context that never ends was taken: %v", err)
	}
}
