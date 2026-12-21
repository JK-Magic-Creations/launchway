package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"
)

// The guard is the only thing of the request that a handler holds: its writer and its body. Everything it does to the connection's own
// writer and body happens under the guard's lock and only while the request has not ended, so once the door has ended the request
// (end), no goroutine of the handler can reach either again, whatever it does: the door may return to net/http while a goroutine of a
// handler that did not stop is still running, and that goroutine gets errors and a header map nobody reads. This is the one rule that
// keeps a client that goes away from crashing the server with a concurrent map write.

// errRequestEnded says the handler wrote or read after the request was over.
var errRequestEnded = errors.New("api: the protocol request has ended")

// guard is the writer a handler is given: it moves a byte only while no unit of the call is open and the request has not ended, renews the
// connection's write deadline for each byte, and remembers whether an answer was started. It owns the header map the handler sets:
// the connection's own header map is written only under the lock, when the answer starts.
type guard struct {
	d      *protocolDoor
	w      http.ResponseWriter
	call   *ProtocolCall
	method string
	rc     *http.ResponseController

	mu    sync.Mutex
	ended bool
	began bool
	// header is what the handler sets; it is copied into the connection's header when the answer starts, and never again.
	header http.Header
}

func newGuard(d *protocolDoor, w http.ResponseWriter, call *ProtocolCall, method string) *guard {
	g := &guard{d: d, w: w, call: call, method: method, rc: http.NewResponseController(w), header: http.Header{}}
	call.guard = g
	return g
}

// end makes the writer and the body refuse everything: the request is over, whatever the handler's goroutine still does. With cut, a
// goroutine that is inside the connection's writer or body (waiting on a slow client) is woken first, by deadlines already past, so end
// does not wait for it: end returns when no call into the connection is under way, and none starts after.
func (g *guard) end(cut bool) {
	if cut {
		past := g.d.cfg.Clock.Now().Add(-time.Second)
		if err := g.rc.SetReadDeadline(past); err != nil && !errors.Is(err, http.ErrNotSupported) {
			g.d.cfg.Logger.Debug("the protocol read deadline cannot be cut", slog.Any("error", err))
		}
		if err := g.rc.SetWriteDeadline(past); err != nil && !errors.Is(err, http.ErrNotSupported) {
			g.d.cfg.Logger.Debug("the protocol write deadline cannot be cut", slog.Any("error", err))
		}
	}
	g.mu.Lock()
	g.ended = true
	g.mu.Unlock()
}

func (g *guard) started() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.began
}

// Header is the header the handler sets, which becomes the answer's when it starts. After the answer began or the request ended it is a
// map nobody reads.
func (g *guard) Header() http.Header {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended || g.began {
		return http.Header{}
	}
	return g.header
}

// begin starts the answer: the handler's header is copied into the connection's, and the status is sent. The lock is held.
func (g *guard) begin(status int) {
	out := g.w.Header()
	for name, values := range g.header {
		out[name] = slices.Clone(values)
	}
	g.began = true
	g.w.WriteHeader(status)
}

func (g *guard) WriteHeader(status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended || g.call.open.Load() || g.began {
		return
	}
	g.begin(status)
}

func (g *guard) Write(p []byte) (int, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case g.ended:
		return 0, errRequestEnded
	case g.call.open.Load():
		return 0, ErrUnitOpen
	}
	if !g.began {
		g.begin(http.StatusOK)
	}
	g.idle(g.rc.SetWriteDeadline)
	return g.w.Write(p)
}

// Flush sends what is written, when no unit is open.
func (g *guard) Flush() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.ended && !g.call.open.Load() {
		if err := g.rc.Flush(); err != nil {
			g.d.cfg.Logger.Debug("the protocol response cannot be flushed", slog.Any("error", err))
		}
	}
}

// Unwrap lets the response controller reach the connection's own writer.
func (g *guard) Unwrap() http.ResponseWriter { return g.w }

// idle gives the connection another idle time to read or write in. A writer that cannot (a recorder) has none to give.
func (g *guard) idle(set func(time.Time) error) {
	if err := set(g.d.cfg.Clock.Now().Add(g.d.limits.IdleTimeout)); err != nil && !errors.Is(err, http.ErrNotSupported) {
		g.d.cfg.Logger.Debug("the protocol deadline cannot be set", slog.Any("error", err))
	}
}

// guardBody is the request body a handler reads: bounded, idle-timed, and shut while a unit is open or the request has ended.
type guardBody struct {
	g    *guard
	in   io.ReadCloser
	read int64
}

func (b *guardBody) Read(p []byte) (int, error) {
	b.g.mu.Lock()
	defer b.g.mu.Unlock()
	limit := b.g.call.bodyLimit
	switch {
	case b.g.ended:
		return 0, errRequestEnded
	case b.g.call.open.Load():
		return 0, ErrUnitOpen
	case b.read >= limit:
		// At the limit, one more byte is one too many; no byte more is the end.
		var one [1]byte
		b.g.idle(b.g.rc.SetReadDeadline)
		if n, err := b.in.Read(one[:]); n > 0 {
			return 0, ErrBodyTooLarge
		} else if err != nil {
			return 0, err
		}
		return 0, nil
	}
	b.g.idle(b.g.rc.SetReadDeadline)
	if room := limit - b.read; int64(len(p)) > room {
		p = p[:room]
	}
	n, err := b.in.Read(p)
	b.read += int64(n)
	return n, err
}

// Close closes the connection's body, once, and never after the request ended.
func (b *guardBody) Close() error {
	b.g.mu.Lock()
	defer b.g.mu.Unlock()
	if b.g.ended {
		return nil
	}
	return b.in.Close()
}
