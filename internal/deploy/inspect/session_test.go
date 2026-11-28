package inspect

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeRelay is the server's relay in memory.
type fakeRelay struct {
	mu      sync.Mutex
	out     []OutFrame
	in      []RelayFrame
	stopAt  int // stop the viewer after this many output frames; 0 never
	stopped bool
}

func (r *fakeRelay) Send(f string) (bool, error) {
	var o OutFrame
	if err := json.Unmarshal([]byte(f), &o); err != nil {
		return false, err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out = append(r.out, o)
	return r.stopAt > 0 && len(r.out) >= r.stopAt, nil
}

func (r *fakeRelay) Recv(ctx context.Context, after int64, wait time.Duration) ([]RelayFrame, bool, error) {
	deadline := time.After(wait)
	for {
		r.mu.Lock()
		var fs []RelayFrame
		for _, f := range r.in {
			if f.Seq > after {
				fs = append(fs, f)
			}
		}
		stopped := r.stopped
		r.mu.Unlock()
		if len(fs) > 0 || stopped {
			return fs, stopped, nil
		}
		select {
		case <-ctx.Done():
			return nil, false, ctx.Err()
		case <-deadline:
			return nil, false, nil
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (r *fakeRelay) push(f InFrame) {
	b, _ := json.Marshal(f)
	r.mu.Lock()
	r.in = append(r.in, RelayFrame{Seq: int64(len(r.in) + 1), Body: string(b)})
	r.mu.Unlock()
}

func (r *fakeRelay) typed(s string) { r.push(InFrame{I: base64.StdEncoding.EncodeToString([]byte(s))}) }

func (r *fakeRelay) text() (string, *int, string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var b strings.Builder
	var code *int
	var note string
	for _, o := range r.out {
		if o.O != "" {
			d, _ := base64.StdEncoding.DecodeString(o.O)
			b.Write(d)
		}
		if o.X != nil {
			code = o.X
		}
		note += o.E
	}
	return b.String(), code, note
}

// fakePods stands in for the cluster: a shell that echoes what it is typed
// and ends on "exit", and a pod whose port is a real local server.
type fakePods struct {
	mu       sync.Mutex
	size     []TermSize
	ran      []string
	dial     string
	debugged DebugSpec
	exitErr  error
}

func (p *fakePods) Exec(ctx context.Context, ns, pod, c string, cmd []string, sio StreamIO) error {
	p.mu.Lock()
	p.ran = append(p.ran, ns+"/"+pod+"/"+c+":"+strings.Join(cmd, " "))
	p.mu.Unlock()
	return p.echo(ctx, sio)
}

func (p *fakePods) echo(ctx context.Context, sio StreamIO) error {
	go func() {
		for s := range sio.Resize {
			p.mu.Lock()
			p.size = append(p.size, s)
			p.mu.Unlock()
		}
	}()
	buf := make([]byte, 256)
	for {
		n, err := sio.Stdin.Read(buf)
		if n > 0 {
			_, _ = sio.Stdout.Write(append([]byte("$ "), buf[:n]...))
			if strings.Contains(string(buf[:n]), "exit") {
				return p.exitErr
			}
		}
		if err != nil || ctx.Err() != nil {
			return ctx.Err()
		}
	}
}

func (p *fakePods) Debug(ctx context.Context, d DebugSpec, sio StreamIO, started func(string)) error {
	p.mu.Lock()
	p.debugged = d
	p.mu.Unlock()
	started("debug-abcde")
	return p.echo(ctx, sio)
}

func (p *fakePods) Forward(ctx context.Context, ns, pod string, port int) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "tcp", p.dial)
}

type exitStatus int

func (e exitStatus) Error() string   { return "exit" }
func (e exitStatus) ExitStatus() int { return int(e) }

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func runAsync(pa PodAccess, r Relay, spec SessionSpec) <-chan SessionEnd {
	ch := make(chan SessionEnd, 1)
	go func() { e, _ := RunSession(context.Background(), pa, r, spec); ch <- e }()
	return ch
}

func TestExecRelaysTerminalBothWays(t *testing.T) {
	pods, r := &fakePods{exitErr: exitStatus(3)}, &fakeRelay{}
	end := runAsync(pods, r, SessionSpec{Kind: "exec", Namespace: "shop", Pod: "web-1", Container: "app", Command: []string{"/bin/sh"}, TTY: true, Cols: 100, Rows: 30})
	r.push(InFrame{R: []uint16{120, 40}})
	r.typed("ls\n")
	waitFor(t, "echo", func() bool { s, _, _ := r.text(); return strings.Contains(s, "$ ls") })
	r.typed("exit\n")
	e := <-end
	_, code, _ := r.text()
	if e.ExitCode == nil || *e.ExitCode != 3 || code == nil || *code != 3 || e.Bytes == 0 {
		t.Fatalf("end %+v frame code %v", e, code)
	}
	pods.mu.Lock()
	defer pods.mu.Unlock()
	if len(pods.ran) != 1 || pods.ran[0] != "shop/web-1/app:/bin/sh" {
		t.Fatalf("ran %v", pods.ran)
	}
	if len(pods.size) < 2 || pods.size[0] != (TermSize{100, 30}) || pods.size[1] != (TermSize{120, 40}) {
		t.Fatalf("sizes %v", pods.size)
	}
}

func TestExecReadOnlyDropsTyping(t *testing.T) {
	pods, r := &fakePods{}, &fakeRelay{}
	end := runAsync(pods, r, SessionSpec{Kind: "exec", Pod: "p", Container: "c", ReadOnly: true, Idle: 300 * time.Millisecond, Max: time.Minute})
	r.typed("rm -rf /\n")
	e := <-end
	// Nothing typed reaches the process: its input is closed from the start, so the shell ends at once.
	if s, _, _ := r.text(); strings.Contains(s, "rm") || e.ExitCode == nil || e.BytesIn != 0 {
		t.Fatalf("read-only let typing through (%q) or ended with %+v", s, e)
	}
}

func TestSessionLimits(t *testing.T) {
	// idle
	e := <-runAsync(&fakePods{}, &fakeRelay{}, SessionSpec{Kind: "exec", Pod: "p", Container: "c", Idle: 200 * time.Millisecond, Max: time.Minute})
	if !strings.Contains(e.Reason, "idle") {
		t.Errorf("idle: %q", e.Reason)
	}
	// maximum duration, with typing going on
	r := &fakeRelay{}
	done := make(chan struct{})
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(20 * time.Millisecond):
				r.typed("x")
			}
		}
	}()
	e = <-runAsync(&fakePods{}, r, SessionSpec{Kind: "exec", Pod: "p", Container: "c", Idle: time.Minute, Max: 300 * time.Millisecond})
	close(done)
	if !strings.Contains(e.Reason, "time limit") {
		t.Errorf("max: %q", e.Reason)
	}
	// bytes
	r = &fakeRelay{}
	end := runAsync(&fakePods{}, r, SessionSpec{Kind: "exec", Pod: "p", Container: "c", Max: time.Minute, MaxBytes: 64})
	r.typed(strings.Repeat("a", 100))
	if e := <-end; !strings.Contains(e.Reason, "limit of 64 bytes") {
		t.Errorf("bytes: %q", e.Reason)
	}
	// the person leaves
	r = &fakeRelay{stopAt: 1}
	end = runAsync(&fakePods{}, r, SessionSpec{Kind: "exec", Pod: "p", Container: "c", Max: time.Minute})
	r.typed("hello")
	if e := <-end; !strings.Contains(e.Reason, "person closed") {
		t.Errorf("close: %q", e.Reason)
	}
	// the server says stop
	r = &fakeRelay{}
	end = runAsync(&fakePods{}, r, SessionSpec{Kind: "exec", Pod: "p", Container: "c", Max: time.Minute})
	r.mu.Lock()
	r.stopped = true
	r.mu.Unlock()
	if e := <-end; !strings.Contains(e.Reason, "person closed") {
		t.Errorf("stop: %q", e.Reason)
	}
}

func TestDebugContainerIsNamedToThePerson(t *testing.T) {
	pods, r := &fakePods{}, &fakeRelay{}
	end := runAsync(pods, r, SessionSpec{Kind: "debug", Namespace: "shop", Pod: "web-1", Target: "app", Image: "tools:1", Command: []string{"sh"}})
	r.typed("exit\n")
	<-end
	pods.mu.Lock()
	defer pods.mu.Unlock()
	if pods.debugged.Image != "tools:1" || pods.debugged.Target != "app" || pods.debugged.Pod != "web-1" {
		t.Fatalf("%+v", pods.debugged)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.out) == 0 || r.out[0].C != "debug-abcde" {
		t.Fatalf("the container's name was not sent: %+v", r.out)
	}
}

func TestForwardHTTPCarriesRequestsAndDropsCookies(t *testing.T) {
	var gotCookie, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		gotCookie, gotPath = req.Header.Get("Cookie"), req.URL.RequestURI()
		w.Header().Set("Set-Cookie", "app=1")
		w.Header().Set("X-App", "yes")
		_, _ = io.WriteString(w, "hello from the pod")
	}))
	defer srv.Close()
	pods, r := &fakePods{dial: srv.Listener.Addr().String()}, &fakeRelay{}
	end := runAsync(pods, r, SessionSpec{Kind: "forward", Namespace: "shop", Pod: "web-1", Port: 8080, Mode: "http", Max: time.Minute})
	r.push(InFrame{Q: &HTTPReq{ID: 7, Method: "GET", Path: "/a?b=1", Headers: map[string][]string{"Cookie": {"launchway_session=SECRET"}, "X-Test": {"1"}}}})
	r.push(InFrame{Q: &HTTPReq{ID: 8, Method: "GET", Path: "//evil.example/x"}})
	r.push(InFrame{Q: &HTTPReq{ID: 9, Method: "CONNECT", Path: "/"}})
	waitFor(t, "three answers", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		n := 0
		for _, o := range r.out {
			if o.B != nil && o.B.End {
				n++
			}
		}
		return n == 3
	})
	r.mu.Lock()
	stat := map[int64]int{}
	var body bytes.Buffer
	var hdr map[string][]string
	for _, o := range r.out {
		if o.H != nil {
			stat[o.H.ID] = o.H.Status
			if o.H.ID == 7 {
				hdr = o.H.Headers
			}
		}
		if o.B != nil && o.B.ID == 7 {
			d, _ := base64.StdEncoding.DecodeString(o.B.D)
			body.Write(d)
		}
	}
	r.mu.Unlock()
	if stat[7] != 200 || stat[8] != 400 || stat[9] != 405 {
		t.Fatalf("statuses %v", stat)
	}
	if body.String() != "hello from the pod" || gotPath != "/a?b=1" || gotCookie != "" {
		t.Fatalf("body %q path %q cookie %q", body.String(), gotPath, gotCookie)
	}
	if _, ok := hdr["Set-Cookie"]; ok || hdr["X-App"][0] != "yes" {
		t.Fatalf("response headers %v", hdr)
	}
	r.push(InFrame{Close: true})
	if e := <-end; !strings.Contains(e.Reason, "closed") {
		t.Fatalf("%+v", e)
	}
}

func TestForwardTCPAndPortCheck(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_, _ = io.Copy(c, c) // echo
		}
	}()
	pods, r := &fakePods{dial: ln.Addr().String()}, &fakeRelay{}
	end := runAsync(pods, r, SessionSpec{Kind: "forward", Pod: "p", Port: 5432, Mode: "tcp", Max: time.Minute})
	r.typed("ping")
	waitFor(t, "echo", func() bool { s, _, _ := r.text(); return s == "ping" })
	r.push(InFrame{Close: true})
	<-end
	if _, err := RunSession(context.Background(), pods, &fakeRelay{}, SessionSpec{Kind: "forward", Port: 70000}); err == nil {
		t.Fatal("a port out of range was opened")
	}
	if _, err := RunSession(context.Background(), pods, &fakeRelay{}, SessionSpec{Kind: "sudo"}); err == nil {
		t.Fatal("an unknown kind ran")
	}
	_ = errors.New
}

func TestForwardLargeBodyArrivesInParts(t *testing.T) {
	var got int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		got = len(b)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()
	pods, r := &fakePods{dial: srv.Listener.Addr().String()}, &fakeRelay{}
	end := runAsync(pods, r, SessionSpec{Kind: "forward", Pod: "p", Port: 80, Mode: "http", Max: time.Minute})
	body := bytes.Repeat([]byte("x"), 150_000)
	for i, off := 0, 0; off < len(body); i, off = i+1, off+40_000 {
		piece := body[off:min(off+40_000, len(body))]
		q := &HTTPReq{ID: 5, Method: "POST", Path: "/up", Part: i, More: off+40_000 < len(body), Body: base64.StdEncoding.EncodeToString(piece)}
		r.push(InFrame{Q: q})
	}
	waitFor(t, "answer", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, o := range r.out {
			if o.B != nil && o.B.End {
				return true
			}
		}
		return false
	})
	if got != 150_000 {
		t.Fatalf("the pod got %d bytes", got)
	}
	// A body beyond the limit is refused, and a part out of order too.
	r.push(InFrame{Q: &HTTPReq{ID: 6, Method: "POST", Path: "/up", Part: 1, More: true, Body: "eA=="}})
	waitFor(t, "refusal", func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		for _, o := range r.out {
			if o.H != nil && o.H.ID == 6 && o.H.Status == 413 {
				return true
			}
		}
		return false
	})
	r.push(InFrame{Close: true})
	<-end
}
