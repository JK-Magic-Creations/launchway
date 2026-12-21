package api_test

import (
	"context"
	"crypto/tls"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// goneClients runs a door on a real server, sends requests whose clients go away while the handler waits, and lets each handler go
// on after that: it keeps setting headers and writing until the writer refuses. The handlers are waited for at the end, so the race
// detector sees every access.
func goneClients(t *testing.T, w *protocolWorld, srv *httptest.Server, client *http.Client, rounds int) (refused int64) {
	t.Helper()
	var wg sync.WaitGroup
	var ended atomic.Int64
	entered := make(chan struct{}, rounds)
	w.handle = func(rw http.ResponseWriter, r *http.Request, _ *api.ProtocolCall) {
		wg.Add(1)
		defer wg.Done()
		// The body is read first: the server notices a client that went away once the body is at its end.
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			t.Error(err)
		}
		entered <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-time.After(30 * time.Second):
			t.Error("the request context did not end after its client went away")
			return
		}
		for i := range 20000 {
			rw.Header().Set("X-Late", strconv.Itoa(i))
			rw.Header().Add("X-Late-Also", "value")
			if _, err := rw.Write([]byte("late")); err != nil {
				ended.Add(1)
				return
			}
		}
	}
	for range rounds {
		ctx, cancel := context.WithCancel(t.Context())
		req, err := http.NewRequestWithContext(ctx, http.MethodPatch, srv.URL+"/v2/acme/app/blobs/uploads/abc", strings.NewReader("a chunk of a blob"))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer good")
		done := make(chan struct{})
		go func() {
			defer close(done)
			res, rerr := client.Do(req)
			if rerr == nil {
				if _, cerr := io.Copy(io.Discard, res.Body); cerr != nil {
					t.Log(cerr)
				}
				if cerr := res.Body.Close(); cerr != nil {
					t.Log(cerr)
				}
			}
		}()
		<-entered
		cancel()
		<-done
	}
	srv.CloseClientConnections()
	wg.Wait()
	return ended.Load()
}

func TestAClientThatGoesAwayWhileItsHandlerGoesOnCannotCrashTheServerOverHTTP1(t *testing.T) {
	w := newProtocolWorld(t)
	srv := httptest.NewServer(w.door())
	t.Cleanup(srv.Close)
	if got := goneClients(t, w, srv, srv.Client(), 60); got == 0 {
		t.Error("no handler found its writer refused after its client went away")
	}
}

func TestAClientThatResetsItsStreamWhileItsHandlerGoesOnCannotCrashTheServerOverHTTP2(t *testing.T) {
	w := newProtocolWorld(t)
	srv := httptest.NewUnstartedServer(w.door())
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	client := srv.Client()
	if tr, ok := client.Transport.(*http.Transport); ok {
		tr.ForceAttemptHTTP2 = true
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12} // the test server's own certificate
	}
	if got := goneClients(t, w, srv, client, 60); got == 0 {
		t.Error("no handler found its writer refused after its stream was reset")
	}
}
