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

// ErrConcurrentUse says a second goroutine of a handler used the writer, the body or the call while another was in the middle of
// something: a handler is one goroutine as far as the door is concerned, and the second is refused, never waited for.
var ErrConcurrentUse = errors.New("api: the protocol request's writer, body and call are used by one goroutine at a time")

// guard is the writer a handler is given: it moves a byte only while no unit of the call is open and the request has not ended, renews the
// connection's write deadline for each byte, and remembers whether an answer was started. It owns the header map the handler sets:
// the connection's own header map is written only under the lock, when the answer starts.
type guard struct {
	d      *protocolDoor
	w      http.ResponseWriter
	call   *ProtocolCall
	method string
	rc     *http.ResponseController

	start time.Time
	// in and out are what has moved in each direction, slowed that a transfer was cut for its time or its rate (the lock guards them).
	in, out lane
	slowed  bool

	mu    sync.Mutex
	ended bool
	began bool
	// open says a unit of the call is open (the lock guards it, so a check of it and the move of a byte are one step).
	open bool
	// refused is what the handler tried that the guard refused where it could not say so (a header written inside a unit): the next
	// write says it, and an answer that was never started is an internal error.
	refused error
	// rmu guards refused alone: a goroutine refused for want of the lock must be able to say so without waiting for it.
	rmu sync.Mutex
	// header is what the handler sets; it is copied into the connection's header when the answer starts, and never again.
	header http.Header
}

func newGuard(d *protocolDoor, w http.ResponseWriter, call *ProtocolCall, method string) *guard {
	g := &guard{d: d, w: w, call: call, method: method, rc: http.NewResponseController(w), header: http.Header{}, start: d.cfg.Clock.Now()}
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
	if !g.mu.TryLock() {
		return http.Header{}
	}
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

// WriteHeader starts the answer with the status. Inside a unit, or from a second goroutine, it is refused and not dropped: the next Write
// says why, and a handler that never writes anything else is answered as an internal error.
func (g *guard) WriteHeader(status int) {
	if !g.mu.TryLock() {
		g.refuse(ErrConcurrentUse)
		return
	}
	defer g.mu.Unlock()
	switch {
	case g.ended || g.began:
		return
	case g.open:
		g.refuse(ErrUnitOpen)
		return
	}
	g.begin(status)
}

// refuse remembers what was refused while the lock was not ours to take.
func (g *guard) refuse(err error) {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	g.refused = errors.Join(g.refused, err)
}

// failure is what the guard refused that the handler could not be told at the time.
func (g *guard) failure() error {
	g.rmu.Lock()
	defer g.rmu.Unlock()
	return g.refused
}

func (g *guard) Write(p []byte) (int, error) {
	if !g.mu.TryLock() {
		return 0, ErrConcurrentUse
	}
	defer g.mu.Unlock()
	switch {
	case g.ended:
		return 0, errRequestEnded
	case g.open:
		return 0, ErrUnitOpen
	}
	if err := g.failure(); err != nil {
		return 0, err
	}
	if !g.began {
		g.begin(http.StatusOK)
	}
	budget, err := g.enter(&g.out)
	if err != nil {
		return 0, err
	}
	g.within(g.rc.SetWriteDeadline, budget)
	began := g.d.cfg.Clock.Now()
	n, err := g.w.Write(p)
	if err != nil {
		return n, err
	}
	return n, g.leave(&g.out, began, n)
}

// Flush sends what is written, when no unit is open.
func (g *guard) Flush() {
	if !g.mu.TryLock() {
		return
	}
	defer g.mu.Unlock()
	if !g.ended && !g.open {
		if err := g.rc.Flush(); err != nil {
			g.d.cfg.Logger.Debug("the protocol response cannot be flushed", slog.Any("error", err))
		}
	}
}

// cut says a transfer was cut for its time or rate.
func (g *guard) cut() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.slowed
}

// guardBody is the request body a handler reads: bounded, idle-timed, and shut while a unit is open or the request has ended.
type guardBody struct {
	g    *guard
	in   io.ReadCloser
	read int64
}

func (b *guardBody) Read(p []byte) (int, error) {
	if !b.g.mu.TryLock() {
		return 0, ErrConcurrentUse
	}
	defer b.g.mu.Unlock()
	limit := b.g.call.bodyLimit
	switch {
	case b.g.ended:
		return 0, errRequestEnded
	case b.g.open:
		return 0, ErrUnitOpen
	case b.read >= limit:
		// At the limit, one more byte is one too many; no byte more is the end.
		var one [1]byte
		budget, err := b.g.enter(&b.g.in)
		if err != nil {
			return 0, err
		}
		b.g.within(b.g.rc.SetReadDeadline, budget)
		if n, err := b.in.Read(one[:]); n > 0 {
			return 0, ErrBodyTooLarge
		} else if err != nil {
			return 0, err
		}
		return 0, nil
	}
	budget, slow := b.g.enter(&b.g.in)
	if slow != nil {
		return 0, slow
	}
	b.g.within(b.g.rc.SetReadDeadline, budget)
	if room := limit - b.read; int64(len(p)) > room {
		p = p[:room]
	}
	began := b.g.d.cfg.Clock.Now()
	n, err := b.in.Read(p)
	b.read += int64(n)
	if err == nil {
		err = b.g.leave(&b.g.in, began, n)
	}
	return n, err
}

// Close closes the connection's body, once, and never after the request ended.
func (b *guardBody) Close() error {
	if !b.g.mu.TryLock() {
		return ErrConcurrentUse
	}
	defer b.g.mu.Unlock()
	if b.g.ended {
		return nil
	}
	return b.in.Close()
}

// openUnit marks a unit of the call open, or refuses: the request ended, a unit is open already, or another goroutine is in the middle of
// a move of a byte. While it is open no byte moves.
func (g *guard) openUnit() error {
	if !g.mu.TryLock() {
		return ErrConcurrentUse
	}
	defer g.mu.Unlock()
	switch {
	case g.ended:
		return errRequestEnded
	case g.open:
		return ErrUnitOpen
	}
	g.open = true
	return nil
}

// closeUnit says the unit is over, and bytes may move again.
func (g *guard) closeUnit() {
	g.mu.Lock()
	g.open = false
	g.mu.Unlock()
}

// narrow lowers the most bytes of body the handler may read, never raises it.
func (g *guard) narrow(n int64) error {
	if !g.mu.TryLock() {
		return ErrConcurrentUse
	}
	defer g.mu.Unlock()
	if n >= 0 && n < g.call.bodyLimit {
		g.call.bodyLimit = n
	}
	return nil
}
