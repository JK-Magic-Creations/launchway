package inspect

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Interactive sessions on the deploy runner: a shell in a container, a
// debug container, a port opened to the browser or to a laptop. The runner
// reaches the cluster and the server relays: both connect out, nothing
// connects in. A session is bounded in time (idle and total) and bytes, and
// ends when either side says so.

// Output frames (runner to the person), one JSON object each.
type OutFrame struct {
	O   string    `json:"o,omitempty"`   // terminal or stream bytes, base64
	N   int       `json:"n,omitempty"`   // for a tcp forward: the connection the bytes are from
	Fin bool      `json:"fin,omitempty"` // for a tcp forward: the pod closed connection N
	E   string    `json:"e,omitempty"`   // a notice from the runner
	X   *int      `json:"x,omitempty"`   // the process ended with this code
	C   string    `json:"c,omitempty"`   // the debug container that was added
	H   *HTTPHead `json:"h,omitempty"`   // an HTTP response's start
	B   *HTTPBody `json:"b,omitempty"`   // a piece of an HTTP response's body
}

// InFrame is what a person sends (JSON object each).
type InFrame struct {
	I     string   `json:"i,omitempty"`   // standard input bytes, base64
	N     int      `json:"n,omitempty"`   // for a tcp forward: the connection the bytes are for (opened on first use)
	Fin   bool     `json:"fin,omitempty"` // for a tcp forward: close connection N
	R     []uint16 `json:"r,omitempty"`   // terminal size: columns, rows
	Q     *HTTPReq `json:"q,omitempty"`   // an HTTP request for a pod's port
	Close bool     `json:"close,omitempty"`
}

// HTTPReq is an HTTP request the browser relay sends to a pod.
type HTTPReq struct {
	ID      int64               `json:"id"`
	Method  string              `json:"method"`
	Path    string              `json:"path"` // with the query, starting with /
	Headers map[string][]string `json:"headers,omitempty"`
	Body    string              `json:"body,omitempty"` // base64
	// A request with a large body comes in several frames with the same ID:
	// Part counts from 0 and More says another follows. Headers are in
	// the first.
	Part int  `json:"part,omitempty"`
	More bool `json:"more,omitempty"`

	raw []byte // the body once the parts are put together
}

// HTTPHead is the start of a pod's response.
type HTTPHead struct {
	ID      int64               `json:"id"`
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers,omitempty"`
}

// HTTPBody is a piece of a response's body.
type HTTPBody struct {
	ID        int64  `json:"id"`
	D         string `json:"d,omitempty"` // base64
	End       bool   `json:"end,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// Limits of a session's pieces.
const (
	MaxHTTPBody     = 8 << 20  // a response's body, in all
	httpPiece       = 96 << 10 // one frame of it
	MaxHTTPRequest  = 1 << 20  // a request's body
	httpConcurrency = 4
	outFlushBytes   = 32 << 10
	outFlushEvery   = 25 * time.Millisecond
	DefaultMaxBytes = 128 << 20
)

// Relay is the runner's end of the server's relay.
type Relay interface {
	// Send passes an output frame on. stop says the person has gone.
	Send(frame string) (stop bool, err error)
	// Recv takes the input frames after seq, waiting up to wait.
	Recv(ctx context.Context, after int64, wait time.Duration) (frames []RelayFrame, stop bool, err error)
}

// RelayFrame is one input frame with its place in the sequence.
type RelayFrame struct {
	Seq  int64
	Body string
}

// SessionSpec says what a session does and its limits.
type SessionSpec struct {
	Kind                      string // exec, debug or forward
	Namespace, Pod, Container string
	Command                   []string
	TTY, ReadOnly             bool
	Cols, Rows                uint16
	Idle, Max                 time.Duration
	MaxBytes                  int64 // output and input together; 0 is DefaultMaxBytes
	// Debug
	Image, Target string
	AsRoot        bool
	// Forward
	Port int
	Mode string // http or tcp
}

// SessionEnd is how a session ended.
type SessionEnd struct {
	Reason   string `json:"reason"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Bytes    int64  `json:"bytes"`
	BytesIn  int64  `json:"bytes_in"`  // what the person sent
	BytesOut int64  `json:"bytes_out"` // what the pod sent back
}

type runningSession struct {
	spec   SessionSpec
	pa     PodAccess
	relay  Relay
	cancel context.CancelCauseFunc
	bytes  atomic.Int64
	in     atomic.Int64 // of bytes, what came from the person
	lastIn atomic.Int64 // Unix ns of the last input or traffic
	sendMu sync.Mutex
}

var errLimit = errors.New("limit")

func (s *runningSession) send(f OutFrame) {
	b, _ := json.Marshal(f)
	s.sendMu.Lock()
	stop, err := s.relay.Send(string(b))
	s.sendMu.Unlock()
	if stop || err != nil {
		s.cancel(errors.New("the person closed the session"))
	}
}

// count adds what a session carries to its total and says whether it is
// still within its limit; fromPerson says the bytes came from the person.
func (s *runningSession) count(n int, fromPerson bool) bool {
	if fromPerson {
		s.in.Add(int64(n))
	}
	max := s.spec.MaxBytes
	if max <= 0 {
		max = DefaultMaxBytes
	}
	if s.bytes.Add(int64(n)) > max {
		s.cancel(fmt.Errorf("%w: the session carried its limit of %d bytes", errLimit, max))
		return false
	}
	return true
}

func (s *runningSession) touch() { s.lastIn.Store(time.Now().UnixNano()) }

// outWriter batches output into frames.
type outWriter struct {
	s    *runningSession
	mu   sync.Mutex
	buf  []byte
	done chan struct{}
}

func newOutWriter(s *runningSession) *outWriter {
	w := &outWriter{s: s, done: make(chan struct{})}
	go func() {
		t := time.NewTicker(outFlushEvery)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				w.flush()
			case <-w.done:
				return
			}
		}
	}()
	return w
}

func (w *outWriter) Write(p []byte) (int, error) {
	if !w.s.count(len(p), false) {
		return 0, errors.New("the session's byte limit was reached")
	}
	w.mu.Lock()
	w.buf = append(w.buf, p...)
	big := len(w.buf) >= outFlushBytes
	w.mu.Unlock()
	if big {
		w.flush()
	}
	return len(p), nil
}

func (w *outWriter) flush() {
	w.mu.Lock()
	b := w.buf
	w.buf = nil
	w.mu.Unlock()
	for len(b) > 0 {
		n := min(len(b), 48<<10)
		w.s.send(OutFrame{O: base64.StdEncoding.EncodeToString(b[:n])})
		b = b[n:]
	}
}

func (w *outWriter) close() { close(w.done); w.flush() }

// RunSession carries out a session until it ends, and reports how.
func RunSession(ctx context.Context, pa PodAccess, relay Relay, spec SessionSpec) (SessionEnd, error) {
	if spec.Idle <= 0 {
		spec.Idle = 10 * time.Minute
	}
	if spec.Max <= 0 {
		spec.Max = time.Hour
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	tctx, stopT := context.WithTimeoutCause(ctx, spec.Max, errors.New("the session reached its time limit"))
	defer stopT()
	s := &runningSession{spec: spec, pa: pa, relay: relay, cancel: cancel}
	s.touch()
	var err error
	var code *int
	switch spec.Kind {
	case "exec", "debug":
		code, err = s.runProcess(tctx)
	case "forward":
		err = s.runForward(tctx)
	default:
		err = fmt.Errorf("unknown session kind %q", spec.Kind)
	}
	end := SessionEnd{Bytes: s.bytes.Load(), BytesIn: s.in.Load(), BytesOut: s.bytes.Load() - s.in.Load(), ExitCode: code, Reason: "the process ended"}
	if spec.Kind == "forward" {
		end.Reason = "the forward ended"
	}
	if c := context.Cause(tctx); c != nil && !errors.Is(c, context.Canceled) {
		end.Reason = c.Error()
	}
	if err != nil && context.Cause(tctx) == nil {
		return end, err
	}
	return end, nil
}

// watch takes input frames from the relay and hands each to on; it also
// ends the session when nobody has typed for the idle limit.
func (s *runningSession) watch(ctx context.Context, on func(InFrame)) {
	var after int64
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if time.Since(time.Unix(0, s.lastIn.Load())) > s.spec.Idle {
					s.cancel(errors.New("the session was idle too long"))
					return
				}
			}
		}
	}()
	go func() {
		backoff := 200 * time.Millisecond
		for ctx.Err() == nil {
			frames, stop, err := s.relay.Recv(ctx, after, 15*time.Second)
			if stop {
				s.cancel(errors.New("the person closed the session"))
				return
			}
			if err != nil {
				select {
				case <-ctx.Done():
					return
				case <-time.After(backoff):
				}
				backoff = min(backoff*2, 5*time.Second)
				continue
			}
			backoff = 200 * time.Millisecond
			for _, f := range frames {
				after = f.Seq
				var in InFrame
				if json.Unmarshal([]byte(f.Body), &in) != nil {
					continue
				}
				if in.Close {
					s.cancel(errors.New("the person closed the session"))
					return
				}
				on(in)
			}
		}
	}()
}

func (s *runningSession) runProcess(ctx context.Context) (*int, error) {
	spec := s.spec
	stdinR, stdinW := io.Pipe()
	resize := make(chan TermSize, 4)
	if spec.Cols > 0 && spec.Rows > 0 {
		resize <- TermSize{spec.Cols, spec.Rows}
	}
	out := newOutWriter(s)
	defer out.close()
	s.watch(ctx, func(in InFrame) {
		if len(in.R) == 2 && in.R[0] > 0 && in.R[1] > 0 {
			select {
			case resize <- TermSize{in.R[0], in.R[1]}:
			default:
			}
		}
		if in.I == "" {
			return
		}
		s.touch()
		if spec.ReadOnly {
			return // watching only: typing is dropped
		}
		b, err := base64.StdEncoding.DecodeString(in.I)
		if err != nil || !s.count(len(b), true) {
			return
		}
		_, _ = stdinW.Write(b)
	})
	go func() { <-ctx.Done(); _ = stdinW.Close() }()
	if spec.ReadOnly {
		_ = stdinW.Close() // a read-only session never has anything to read from: nothing typed can reach the process
	}
	sio := StreamIO{Stdin: stdinR, Stdout: out, TTY: spec.TTY, Resize: resize}
	if !spec.TTY {
		sio.Stderr = out
	}
	var err error
	if spec.Kind == "debug" {
		err = s.pa.Debug(ctx, DebugSpec{Namespace: spec.Namespace, Pod: spec.Pod, Target: spec.Target, Image: spec.Image, Command: spec.Command, AsRoot: spec.AsRoot}, sio, func(name string) { s.send(OutFrame{C: name}) })
	} else {
		err = s.pa.Exec(ctx, spec.Namespace, spec.Pod, spec.Container, spec.Command, sio)
	}
	var code *int
	if err != nil && ctx.Err() == nil {
		if c, ok := exitCode(err); ok {
			code, err = &c, nil
		} else {
			s.send(OutFrame{E: "the session ended: " + err.Error()})
		}
	}
	if err == nil && code == nil && ctx.Err() == nil {
		z := 0
		code = &z
	}
	if code != nil {
		s.send(OutFrame{X: code})
	}
	return code, err
}

// exitCode reads a non-zero exit from the error a remote command returns.
func exitCode(err error) (int, bool) {
	var ce interface{ ExitStatus() int }
	if errors.As(err, &ce) {
		return ce.ExitStatus(), true
	}
	return 0, false
}

func (s *runningSession) runForward(ctx context.Context) error {
	spec := s.spec
	if spec.Port < 1 || spec.Port > 65535 {
		return fmt.Errorf("port %d is not a port", spec.Port)
	}
	if spec.Mode == "tcp" {
		return s.runTCP(ctx)
	}
	sem := make(chan struct{}, httpConcurrency)
	parts := map[int64]*HTTPReq{}
	s.watch(ctx, func(in InFrame) {
		if in.Q == nil {
			return
		}
		s.touch()
		q, ok := assemble(parts, *in.Q)
		if !ok {
			if q.ID != 0 {
				s.send(OutFrame{H: &HTTPHead{ID: q.ID, Status: http.StatusRequestEntityTooLarge}, E: "the request is not valid or too large"})
				s.send(OutFrame{B: &HTTPBody{ID: q.ID, End: true}})
			}
			return
		}
		select {
		case sem <- struct{}{}:
			go func() { defer func() { <-sem }(); s.serveHTTP(ctx, q) }()
		default:
			s.send(OutFrame{H: &HTTPHead{ID: q.ID, Status: http.StatusServiceUnavailable}, E: "too many requests at once"})
			s.send(OutFrame{B: &HTTPBody{ID: q.ID, End: true}})
		}
	})
	<-ctx.Done()
	return nil
}

// assemble puts the parts of a request together. It returns the request and
// true once it is whole; ok false with an ID says it was refused.
func assemble(pending map[int64]*HTTPReq, q HTTPReq) (HTTPReq, bool) {
	if !q.More && q.Part == 0 {
		return q, true
	}
	cur := pending[q.ID]
	if q.Part == 0 {
		if len(pending) >= httpConcurrency*2 {
			return HTTPReq{ID: q.ID}, false
		}
		cur = &q
		pending[q.ID] = cur
	} else if cur == nil || q.Part != cur.Part+1 {
		delete(pending, q.ID)
		return HTTPReq{ID: q.ID}, false
	}
	piece, err := base64.StdEncoding.DecodeString(q.Body)
	if q.Part == 0 {
		piece, err = base64.StdEncoding.DecodeString(cur.Body)
		cur.Body = ""
	}
	if err != nil || len(cur.raw)+len(piece) > MaxHTTPRequest {
		delete(pending, q.ID)
		return HTTPReq{ID: q.ID}, false
	}
	cur.raw = append(cur.raw, piece...)
	cur.Part = q.Part
	if q.More {
		return HTTPReq{}, false
	}
	delete(pending, q.ID)
	cur.More = false
	return *cur, true
}

// MaxForwardConns bounds the connections one tcp forward carries at once.
const MaxForwardConns = 8

// tcpConns is the connections of a tcp forward, by number.
type tcpConns struct {
	mu sync.Mutex
	m  map[int]net.Conn
}

func (s *runningSession) runTCP(ctx context.Context) error {
	var cs tcpConns
	cs.m = map[int]net.Conn{}
	defer func() {
		cs.mu.Lock()
		for _, c := range cs.m {
			_ = c.Close()
		}
		cs.mu.Unlock()
	}()
	out := newOutWriter(s)
	defer out.close()
	open := func(n int) net.Conn {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		if c, ok := cs.m[n]; ok {
			return c
		}
		if len(cs.m) >= MaxForwardConns {
			s.send(OutFrame{E: fmt.Sprintf("more than %d connections at once", MaxForwardConns), N: n, Fin: true})
			return nil
		}
		c, err := s.pa.Forward(ctx, s.spec.Namespace, s.spec.Pod, s.spec.Port)
		if err != nil {
			s.send(OutFrame{E: "could not open the port: " + err.Error(), N: n, Fin: true})
			return nil
		}
		cs.m[n] = c
		go func() {
			buf := make([]byte, 32<<10)
			for {
				k, err := c.Read(buf)
				if k > 0 {
					s.touch()
					out.flush() // keep the order of frames of different connections
					if !s.count(k, false) {
						return
					}
					s.send(OutFrame{O: base64.StdEncoding.EncodeToString(buf[:k]), N: n})
				}
				if err != nil {
					break
				}
			}
			cs.mu.Lock()
			delete(cs.m, n)
			cs.mu.Unlock()
			_ = c.Close()
			s.send(OutFrame{N: n, Fin: true})
		}()
		return c
	}
	s.watch(ctx, func(in InFrame) {
		if in.I == "" && !in.Fin {
			return
		}
		s.touch()
		if in.Fin {
			cs.mu.Lock()
			if c, ok := cs.m[in.N]; ok {
				_ = c.Close()
			}
			cs.mu.Unlock()
			return
		}
		b, err := base64.StdEncoding.DecodeString(in.I)
		if err != nil || !s.count(len(b), true) {
			return
		}
		if c := open(in.N); c != nil {
			_, _ = c.Write(b)
		}
	})
	<-ctx.Done()
	return nil
}

var hopHeaders = map[string]bool{"connection": true, "keep-alive": true, "proxy-authenticate": true, "proxy-authorization": true, "te": true, "trailer": true,
	"transfer-encoding": true, "upgrade": true, "host": true, "content-length": true, "cookie": true, "set-cookie": true, "accept-encoding": true, "content-encoding": true}

func (s *runningSession) serveHTTP(ctx context.Context, q HTTPReq) {
	fail := func(status int, why string) {
		s.send(OutFrame{H: &HTTPHead{ID: q.ID, Status: status}, E: why})
		s.send(OutFrame{B: &HTTPBody{ID: q.ID, End: true}})
	}
	if !strings.HasPrefix(q.Path, "/") || strings.HasPrefix(q.Path, "//") || strings.ContainsAny(q.Path, "\r\n ") {
		fail(http.StatusBadRequest, "the path is not valid")
		return
	}
	switch q.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
	default:
		fail(http.StatusMethodNotAllowed, "that method is not carried")
		return
	}
	var body io.Reader
	if q.Body != "" || q.raw != nil {
		b, err := base64.StdEncoding.DecodeString(q.Body)
		if q.raw != nil {
			b, err = q.raw, nil
		}
		if err != nil || len(b) > MaxHTTPRequest {
			fail(http.StatusBadRequest, "the request body is not valid or too large")
			return
		}
		if !s.count(len(b), true) {
			return
		}
		body = strings.NewReader(string(b))
	}
	client := &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true, ResponseHeaderTimeout: 30 * time.Second,
			DialContext: func(c context.Context, _, _ string) (net.Conn, error) {
				return s.pa.Forward(c, s.spec.Namespace, s.spec.Pod, s.spec.Port)
			}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, q.Method, "http://pod.invalid"+q.Path, body)
	if err != nil {
		fail(http.StatusBadRequest, "the request is not valid")
		return
	}
	for k, vs := range q.Headers {
		if hopHeaders[strings.ToLower(k)] {
			continue
		}
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	resp, err := client.Do(req)
	if err != nil {
		fail(http.StatusBadGateway, "the pod did not answer: "+err.Error())
		return
	}
	defer resp.Body.Close()
	h := map[string][]string{}
	for k, vs := range resp.Header {
		if !hopHeaders[strings.ToLower(k)] {
			h[k] = vs
		}
	}
	s.send(OutFrame{H: &HTTPHead{ID: q.ID, Status: resp.StatusCode, Headers: h}})
	total := 0
	buf := make([]byte, httpPiece)
	for {
		n, rerr := io.ReadFull(resp.Body, buf)
		if n > 0 {
			total += n
			if total > MaxHTTPBody || !s.count(n, false) {
				s.send(OutFrame{B: &HTTPBody{ID: q.ID, End: true, Truncated: true}})
				return
			}
			s.touch()
			s.send(OutFrame{B: &HTTPBody{ID: q.ID, D: base64.StdEncoding.EncodeToString(buf[:n])}})
		}
		if rerr != nil {
			break
		}
	}
	s.send(OutFrame{B: &HTTPBody{ID: q.ID, End: true}})
}

// SessionRequest is what the server sends a runner to start a session.
type SessionRequest struct {
	Pod         string   `json:"pod"`
	Container   string   `json:"container,omitempty"`
	Command     []string `json:"command,omitempty"`
	TTY         bool     `json:"tty,omitempty"`
	ReadOnly    bool     `json:"read_only,omitempty"`
	Cols        uint16   `json:"cols,omitempty"`
	Rows        uint16   `json:"rows,omitempty"`
	IdleSeconds int      `json:"idle_seconds,omitempty"`
	MaxSeconds  int      `json:"max_seconds,omitempty"`
	MaxBytes    int64    `json:"max_bytes,omitempty"`
	Image       string   `json:"image,omitempty"`
	Port        int      `json:"port,omitempty"`
	Mode        string   `json:"mode,omitempty"`
}
