package access_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationkey"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn/webauthntest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// apiWorld is a server of an installation behind a real listener, an Organization with its Owner signed in, and a pool.
type apiWorld struct {
	t     *testing.T
	w     *world
	s     *server
	ts    *httptest.Server
	scope tenancy.Scope
	slug  string
	owner *browser
	pool  access.Pool
}

func newAPIWorld(t *testing.T, size wall.Pool) *apiWorld {
	t.Helper()
	w := newWorldWith(t, size)
	s := w.server()
	f := &apiWorld{t: t, w: w, s: s, ts: httptest.NewServer(s.srv), slug: "acme"}
	t.Cleanup(f.ts.Close)
	f.scope, f.owner, _ = s.owner(f.slug, webauthntest.New(origin, "launchway.test"))
	f.pool = f.makePool(f.owner, f.slug, "builders")
	return f
}

// makePool makes a pool of the Organization as the browser's member.
func (f *apiWorld) makePool(b *browser, slug, name string) access.Pool {
	f.t.Helper()
	r := f.s.do(b, "POST", "/v1/organizations/"+slug+"/station-pools", map[string]string{"name": name})
	var p access.Pool
	if err := json.Unmarshal(r.body, &p); r.status != 201 || err != nil || p.Name != name {
		f.t.Fatalf("make the pool: %d %s", r.status, r.body)
	}
	return p
}

// issue issues a join code for the pool as the browser's member.
func (f *apiWorld) issue(b *browser, slug string, pool uuid.UUID, labels []string, uses int) access.JoinCode {
	f.t.Helper()
	if labels == nil {
		labels = []string{}
	}
	r := f.s.do(b, "POST", "/v1/organizations/"+slug+"/station-pools/"+pool.String()+"/join-codes", map[string]any{"labels": labels, "uses": uses})
	var c access.JoinCode
	if err := json.Unmarshal(r.body, &c); r.status != 201 || err != nil || c.Code == "" {
		f.t.Fatalf("issue the code: %d %s", r.status, r.body)
	}
	return c
}

// join joins a new Station with the code through the API, from an address of its own.
func (f *apiWorld) join(code string) *station {
	f.t.Helper()
	st := newStationKey(f.t)
	r := f.joinAs(st, code)
	var j access.Joined
	if err := json.Unmarshal(r.body, &j); r.status != 200 || err != nil {
		f.t.Fatalf("join: %d %s", r.status, r.body)
	}
	st.joined = j
	return st
}

func (f *apiWorld) joinAs(st *station, code string) reply {
	f.t.Helper()
	n := joins.Add(1)
	b := newBrowser(fmt.Sprintf("198.51.%d.%d", n/250%250, n%250))
	return f.s.do(b, "POST", "/v1/stations/join", map[string]string{"code": code, "public_key": stationkey.EncodeKey(st.pub), "proof": stationkey.JoinProof(st.key, code)}, access.CSRFHeader, "")
}

// bodyOf is the bytes a body is sent as: none for nil.
func bodyOf(t *testing.T, body any) []byte {
	t.Helper()
	if body == nil {
		return nil
	}
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// request is a request the Station signs, as the Station program does: its method, path and query, the bytes of its body and its
// Idempotency-Key when it has one.
func (f *apiWorld) request(st *station, method, target string, body any, idem ...string) *http.Request {
	f.t.Helper()
	path, query, _ := strings.Cut(target, "?")
	key := strings.Join(idem, "")
	token, err := stationkey.NewFor(st.key, st.joined.Organization, st.joined.Station, st.joined.KeyVersion,
		stationkey.Request{Method: method, Path: path, RawQuery: query, IdempotencyKey: key, Body: bodyOf(f.t, body)}, f.w.clk.Now(), time.Minute)
	if err != nil {
		f.t.Fatal(err)
	}
	return f.signedWith(token, method, target, body, key)
}

// signedWith is a request that carries a token already made, with the body and the Idempotency-Key it is sent with: which are
// not the ones the token was signed for when a test changes them.
func (f *apiWorld) signedWith(token, method, target string, body any, idem string) *http.Request {
	f.t.Helper()
	var rd io.Reader
	if data := bodyOf(f.t, body); data != nil {
		rd = bytes.NewReader(data)
	}
	r := httptest.NewRequestWithContext(f.t.Context(), method, target, rd)
	r.RemoteAddr = "203.0.113.20:40000"
	r.Header.Set("Authorization", "Station "+token)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if idem != "" {
		r.Header.Set("Idempotency-Key", idem)
	}
	return r
}

// serve answers a request in process.
func (f *apiWorld) serve(r *http.Request) reply { return f.serveOn(f.s, r) }

// serveOn answers a request in process on a server of the installation.
func (f *apiWorld) serveOn(s *server, r *http.Request) reply {
	f.t.Helper()
	rec := httptest.NewRecorder()
	s.srv.ServeHTTP(rec, r)
	res := rec.Result()
	defer func() {
		if err := res.Body.Close(); err != nil {
			f.t.Error(err)
		}
	}()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		f.t.Fatal(err)
	}
	return reply{status: res.StatusCode, body: data, header: res.Header}
}

// as sends a Station's request in process.
func (f *apiWorld) as(st *station, method, target string, body any) reply {
	f.t.Helper()
	return f.serve(f.request(st, method, target, body))
}

func itemPath(slug string, item uuid.UUID, tail string) string {
	return "/v1/organizations/" + slug + "/station-items/" + item.String() + "/" + tail
}

// enqueue queues an item for the pool and wakes the Stations waiting for it once it is committed, as the code that queues work does.
func (f *apiWorld) enqueue(pool uuid.UUID, labels ...string) uuid.UUID {
	f.t.Helper()
	var wakes []func()
	var id uuid.UUID
	write(f.t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		id, err = f.s.queue.Enqueue(ctx, tx, f.scope, stations.Item{Pool: pool, Kind: "test.step", Subject: uuid.New(), Labels: labels}, func(fn func()) error {
			wakes = append(wakes, fn)
			return nil
		})
		return err
	})
	for _, wake := range wakes {
		wake()
	}
	return id
}

// claimStream is an open stream of a claim, read by the test.
type claimStream struct {
	t      *testing.T
	res    *http.Response
	rd     *bufio.Reader
	cancel context.CancelFunc
}

// frame is an event the server wrote, or a comment (event "#").
type frame struct{ event, data string }

// open opens the claim stream as the Station on the real listener; a status other than 200 is returned as a reply.
func (f *apiWorld) open(st *station, query string) (*claimStream, *reply) {
	f.t.Helper()
	return f.openAs(st, claimsPath+query)
}

// claimsPath is the route of the claim of the Station's Organization.
const claimsPath = "/v1/organizations/acme/station-claims"

// openAs opens the claim stream of the target, signed for it by the Station.
func (f *apiWorld) openAs(st *station, target string) (*claimStream, *reply) {
	f.t.Helper()
	return f.openToken(tokenOf(f.request(st, "GET", target, nil)), target)
}

// tokenOf is the token of a request a Station signed.
func tokenOf(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Station ")
}

// expect says what a reply was, when it is not the status wanted.
func expect(t *testing.T, r reply, status int, what string) {
	t.Helper()
	if r.status != status {
		t.Errorf("%s: %d %s, want %d", what, r.status, r.body, status)
	}
}

// openToken opens the claim stream of the target with a token already made, for the target or not.
func (f *apiWorld) openToken(token, target string) (*claimStream, *reply) {
	f.t.Helper()
	ctx, cancel := context.WithCancel(f.t.Context())
	req, err := http.NewRequestWithContext(ctx, "GET", f.ts.URL+target, nil)
	if err != nil {
		cancel()
		f.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Station "+token)
	res, err := f.ts.Client().Do(req)
	if err != nil {
		cancel()
		f.t.Fatal(err)
	}
	if res.StatusCode != 200 {
		defer cancel()
		defer func() {
			if cerr := res.Body.Close(); cerr != nil {
				f.t.Error(cerr)
			}
		}()
		body, rerr := io.ReadAll(res.Body)
		if rerr != nil {
			f.t.Fatal(rerr)
		}
		return nil, &reply{status: res.StatusCode, body: body, header: res.Header}
	}
	s := &claimStream{t: f.t, res: res, rd: bufio.NewReader(res.Body), cancel: cancel}
	f.t.Cleanup(s.leave)
	return s, nil
}

func (s *claimStream) leave() {
	s.cancel()
	if err := s.res.Body.Close(); err != nil {
		s.t.Log(err)
	}
}

// next reads the next thing the server wrote: an event, or a comment (the heartbeat; event "#"), skipping the retry the stream opens
// with.
func (s *claimStream) next() frame {
	s.t.Helper()
	var f frame
	for {
		line, err := s.rd.ReadString('\n')
		if err != nil {
			s.t.Fatalf("the stream ended while an event was awaited: %v (so far %+v)", err, f)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case line == "" && f.event != "":
			return f
		case strings.HasPrefix(line, ": "):
			return frame{event: "#", data: strings.TrimPrefix(line, ": ")}
		case strings.HasPrefix(line, "event: "):
			f.event = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			f.data = strings.TrimPrefix(line, "data: ")
		}
	}
}

// event is next, skipping the comments.
func (s *claimStream) event() frame {
	s.t.Helper()
	for {
		if f := s.next(); f.event != "#" {
			return f
		}
	}
}

// claimed reads the claimed event the stream sends.
func (s *claimStream) claimed() access.StationClaimed {
	s.t.Helper()
	f := s.event()
	var out access.StationClaimed
	if f.event != "claimed" || json.Unmarshal([]byte(f.data), &out) != nil || len(out.Items) == 0 {
		s.t.Fatalf("the event was %+v, want claimed with items", f)
	}
	return out
}

// beat moves the installation's time by d and gives each open stream one beat of its heartbeat, at which it checks its caller again
// when recheck-ms have passed.
func (f *apiWorld) beat(d time.Duration) {
	f.t.Helper()
	f.w.clk.Advance(d)
	ctx, cancel := context.WithTimeout(f.t.Context(), 10*time.Second)
	defer cancel()
	select {
	case f.s.pace <- struct{}{}:
	case <-ctx.Done():
		f.t.Fatal("no stream took the beat")
	}
}

// waiting waits until n Stations wait on the server.
func (f *apiWorld) waiting(n int) {
	f.t.Helper()
	for f.s.waiters.Waiting() != n {
		if f.t.Context().Err() != nil {
			f.t.Fatalf("%d Stations wait, want %d", f.s.waiters.Waiting(), n)
		}
		runtime.Gosched()
	}
}
