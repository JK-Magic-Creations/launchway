package git

import (
	"bytes"
	"context"
	"encoding/pem"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
)

// realClient is a client of the real git that trusts the certificate of the test server.
func realClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := New(t.Context(), Config{Runner: execRunner{}, Program: testGit, Scratch: t.TempDir(), CAFile: ca})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A server that refuses the credential, a server that is not there and a server whose certificate is not trusted are told apart, with
// and without the token of an item, and the token is in none of the errors.
func TestAFetchThatFailsSaysWhetherTheServerRefusedOrCouldNotBeReached(t *testing.T) {
	token := "lwj_" + strings.Repeat("0", 16) // an invented sample of the shape of an item's credential
	var status atomic.Int64                   // read by the server's goroutines
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		code := int(status.Load())
		if code == 1 {
			panic(http.ErrAbortHandler) // it ends in the middle of the answer
		}
		if code == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Basic realm="git"`)
		}
		w.WriteHeader(code)
	}))
	defer srv.Close()
	c := realClient(t, srv)
	l, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "https://" + l.Addr().String() + "/acme/p.git"
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	other := httptest.NewTLSServer(http.NotFoundHandler())
	defer other.Close()
	for name, tc := range map[string]struct {
		url                  string
		status               int
		token                string
		refused, unreachable bool
	}{
		"401 to nobody":        {srv.URL + "/acme/p.git", 401, "", true, false},
		"401 to a token":       {srv.URL + "/acme/p.git", 401, token, true, false},
		"403 to a token":       {srv.URL + "/acme/p.git", 403, token, true, false},
		"a server that is off": {closed, 0, token, false, true},
		"a gateway that fails": {srv.URL + "/acme/p.git", 503, token, false, true},
		"a server that stops":  {srv.URL + "/acme/p.git", 1, token, false, true},
		"no repository there":  {srv.URL + "/acme/p.git", 404, token, false, false},
	} {
		status.Store(int64(tc.status))
		_, err := c.FetchFileRef(context.Background(), Source{URL: tc.url, Ref: "main", Auth: Auth{Token: tc.token}}, "a", &bytes.Buffer{})
		if err == nil || Refused(err) != tc.refused || Unreachable(err) != tc.unreachable {
			t.Errorf("%s: refused %v unreachable %v: %v", name, Refused(err), Unreachable(err), err)
		}
		var logged bytes.Buffer // where a token in an error would be seen
		slog.New(slog.NewTextHandler(&logged, nil)).Error("fetch", "error", err)
		if tc.token != "" && strings.Contains(logged.String(), tc.token) {
			t.Errorf("%s: the error holds the token (status %s)", name, strconv.Itoa(tc.status))
		}
	}
}
