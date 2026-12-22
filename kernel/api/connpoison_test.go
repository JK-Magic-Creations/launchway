package api_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// slowAuthn takes its time over a request that asks it to, as a database that is away does.
type slowAuthn struct {
	api.Authenticator
	wait time.Duration
}

func (a slowAuthn) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	if r.Header.Get("X-Slow") != "" {
		if err := wait.For(ctx, "a slow database", a.wait); err != nil {
			return api.Principal{}, err
		}
	}
	return a.Authenticator.Authenticate(ctx, r)
}

// slowWorld is a server whose requests have four seconds, so the body of one had three, and whose authentication takes longer
// than those three for a request that asks.
func slowWorld(t *testing.T) *world {
	t.Helper()
	return newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		core := api.CoreContract()
		core.Data = []byte(strings.ReplaceAll(string(core.Data), "timeout-ms: 15000", "timeout-ms: 4000"))
		cfg.Core = &core
		cfg.Authenticator = slowAuthn{Authenticator: cfg.Authenticator, wait: 3300 * time.Millisecond}
	}})
}

// send makes one request on the client and says its status, and whether the connection had been used before.
func send(t *testing.T, client *http.Client, method, url, body string, slow bool) (status int, reused bool, proto int) {
	t.Helper()
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }})
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer alice")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if slow {
		req.Header.Set("X-Slow", "1")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.Copy(io.Discard, resp.Body); err != nil {
		t.Fatal(err)
	}
	if err = resp.Body.Close(); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, reused, resp.ProtoMajor
}

// A request that takes longer than the time its body had, and is answered, leaves its connection good for the next: a proxy
// sends other people's requests on it.
func TestASlowRequestLeavesItsConnectionGood(t *testing.T) {
	w := slowWorld(t)
	for name, c := range map[string]struct{ method, path, body string }{
		"without a body": {"GET", whoamiPath, ""},
		"with a body":    {"POST", thingsPath, `{"name":"one"}`},
	} {
		t.Run(name, func(t *testing.T) {
			client := &http.Client{Transport: &http.Transport{}}
			defer client.CloseIdleConnections()
			first, _, _ := send(t, client, c.method, w.ts.URL+c.path, c.body, true)
			if first >= 300 {
				t.Fatalf("the slow request: %d", first)
			}
			next, reused, _ := send(t, client, "GET", w.ts.URL+whoamiPath, "", false)
			if next != 200 {
				t.Errorf("the next request: %d", next)
			}
			if !reused {
				t.Error("the next request had a connection of its own")
			}
		})
	}
}

// HTTP/2 has no connection to lose: a slow request and the next are both answered, on one connection.
func TestASlowRequestOverHTTP2IsAnswered(t *testing.T) {
	w := slowWorld(t)
	ts := httptest.NewUnstartedServer(w.srv)
	ts.EnableHTTP2 = true
	ts.StartTLS()
	t.Cleanup(ts.Close)
	if status, _, proto := send(t, ts.Client(), "GET", ts.URL+whoamiPath, "", true); status != 200 || proto != 2 {
		t.Fatalf("the slow request: %d HTTP/%d", status, proto)
	}
	if status, reused, _ := send(t, ts.Client(), "GET", ts.URL+whoamiPath, "", false); status != 200 || !reused {
		t.Errorf("the next request: %d, reused %v", status, reused)
	}
}

// An answer on a connection whose context has ended closes it, so nobody else's request is put on it.
func TestAnAnswerOnAnEndedConnectionClosesIt(t *testing.T) {
	w := newWorld(t, options{})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(ctx, "GET", whoamiPath, nil)
	req.Header.Set("Authorization", "Bearer alice")
	w.srv.ServeHTTP(rec, req)
	if got := rec.Header().Get("Connection"); got != "close" {
		t.Errorf("Connection: %q (status %d)", got, rec.Code)
	}
}

// A client that leaves still ends the work done for it.
func TestAClientThatLeavesEndsItsRequest(t *testing.T) {
	ended := make(chan error, 1)
	entered := make(chan struct{}, 1)
	w := newWorld(t, options{tweak: func(_ *world, cfg *api.Config) {
		cfg.Authenticator = watching{Authenticator: cfg.Authenticator, entered: entered, ended: ended}
	}})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", w.ts.URL+whoamiPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer alice")
	task := spawn.Go(ctx, "test-client", func(context.Context) error {
		resp, derr := w.ts.Client().Do(req)
		if derr != nil {
			return derr
		}
		return resp.Body.Close()
	})
	<-entered
	cancel()
	select {
	case err := <-ended:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("the request's work ended with %v, want the client's leaving", err)
		}
	case <-t.Context().Done():
		t.Fatal("the request did not end")
	}
	if werr := task.Wait(t.Context()); werr == nil {
		t.Error("the client was answered")
	}
}

type watching struct {
	api.Authenticator
	entered chan struct{}
	ended   chan error
}

func (a watching) Authenticate(ctx context.Context, _ *http.Request) (api.Principal, error) {
	a.entered <- struct{}{}
	err := wait.For(ctx, "the client to leave", 10*time.Second)
	a.ended <- err
	return api.Principal{}, api.ErrUnauthenticated
}
