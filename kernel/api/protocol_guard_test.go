package api_test

import (
	"context"
	"crypto/tls"
	"errors"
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
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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
	srv := httptest.NewServer(w.realDoor())
	t.Cleanup(srv.Close)
	if got := goneClients(t, w, srv, srv.Client(), 60); got == 0 {
		t.Error("no handler found its writer refused after its client went away")
	}
}

func TestAClientThatResetsItsStreamWhileItsHandlerGoesOnCannotCrashTheServerOverHTTP2(t *testing.T) {
	w := newProtocolWorld(t)
	srv := httptest.NewUnstartedServer(w.realDoor())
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

func TestAHandlerCannotReachTheConnectionThroughTheResponseController(t *testing.T) {
	w := newProtocolWorld(t)
	got := map[string]error{}
	w.handle = func(rw http.ResponseWriter, _ *http.Request, _ *api.ProtocolCall) {
		rc := http.NewResponseController(rw)
		_, _, got["hijack"] = rc.Hijack()
		got["read deadline"] = rc.SetReadDeadline(time.Now().Add(-time.Hour))
		got["write deadline"] = rc.SetWriteDeadline(time.Now().Add(-time.Hour))
		got["full duplex"] = rc.EnableFullDuplex()
		rw.WriteHeader(http.StatusNoContent)
	}
	srv := httptest.NewServer(w.realDoor())
	t.Cleanup(srv.Close)
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, srv.URL+"/v2/acme/app/tags/list", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer good")
	res, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if err = res.Body.Close(); err != nil || res.StatusCode != http.StatusNoContent {
		t.Fatalf("the answer after the handler tried the controller: %d, %v, want it served", res.StatusCode, err)
	}
	for name, err := range got {
		if !errors.Is(err, http.ErrNotSupported) {
			t.Errorf("%s through the response controller: %v, want ErrNotSupported", name, err)
		}
	}
}

// signalledPipe is a body that says when it is read, and then waits for the test to give it bytes.
type signalledPipe struct {
	*io.PipeReader
	reading chan struct{}
}

func (s signalledPipe) Read(p []byte) (int, error) {
	select {
	case s.reading <- struct{}{}:
	default:
	}
	return s.PipeReader.Read(p)
}

func TestASecondGoroutineOfAHandlerIsRefusedWhileTheFirstMovesBytesAndNeverWaitedFor(t *testing.T) {
	w := newProtocolWorld(t)
	pr, pw := io.Pipe()
	reading := make(chan struct{}, 1)
	var write, limit, unit, header error
	var headerMap http.Header
	done := make(chan struct{})
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		go func() {
			defer close(done)
			if _, err := r.Body.Read(make([]byte, 8)); err != nil {
				t.Error(err)
			}
		}()
		<-reading
		_, write = rw.Write([]byte("from the other goroutine"))
		limit = call.LimitBody(10)
		unit = call.Read(r.Context(), func(context.Context, *work.Unit) error { return nil })
		headerMap = rw.Header()
		headerMap.Set("X-Mine", "no")
		rw.WriteHeader(http.StatusTeapot)
		_, header = rw.Write([]byte("later"))
		if _, err := pw.Write([]byte("bytes")); err != nil {
			t.Error(err)
		}
		<-done
		rw.WriteHeader(http.StatusNoContent)
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPatch, "http://registry.example.com/v2/acme/app/blobs/uploads/abc", signalledPipe{PipeReader: pr, reading: reading})
	req.ContentLength = -1
	req.Header.Set("Authorization", "Bearer good")
	res := httptest.NewRecorder()
	w.door().ServeHTTP(res, req)
	for name, err := range map[string]error{"a write": write, "a narrowing of the body": limit, "a unit": unit} {
		if !errors.Is(err, api.ErrConcurrentUse) {
			t.Errorf("%s while the body is being read: %v, want ErrConcurrentUse", name, err)
		}
	}
	if !errors.Is(header, api.ErrConcurrentUse) {
		t.Errorf("a write after a header the other goroutine could not set: %v, want the refusal to be remembered", header)
	}
	if res.Code == http.StatusTeapot || res.Header().Get("X-Mine") != "" {
		t.Errorf("a header of a refused goroutine reached the answer: %d %v", res.Code, res.Header())
	}
}

func TestAHeaderWrittenInsideAUnitIsRefusedAndNeverDroppedInSilence(t *testing.T) {
	w := newProtocolWorld(t)
	var after error
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		if err := call.Read(r.Context(), func(context.Context, *work.Unit) error {
			rw.WriteHeader(http.StatusAccepted)
			return nil
		}); err != nil {
			t.Error(err)
		}
		_, after = rw.Write([]byte("body"))
	}
	res := w.do(w.door(), http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil)
	if !errors.Is(after, api.ErrUnitOpen) {
		t.Errorf("a write after a header was written inside a unit: %v, want ErrUnitOpen", after)
	}
	if res.Code != http.StatusInternalServerError {
		t.Errorf("an answer whose only header was refused: %d, want an internal error and not an empty success", res.Code)
	}
	// A handler that writes nothing else after the refused header is answered in the same way.
	w.handle = func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
		if err := call.Read(r.Context(), func(context.Context, *work.Unit) error { rw.WriteHeader(http.StatusAccepted); return nil }); err != nil {
			t.Error(err)
		}
	}
	if res = w.do(w.door(), http.MethodGet, "/v2/acme/app/tags/list", "Bearer good", nil); res.Code != http.StatusInternalServerError {
		t.Errorf("a handler that only wrote a header inside a unit: %d, want 500", res.Code)
	}
}
