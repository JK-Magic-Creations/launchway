package role

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// errTooLarge is a request body over its limit, however it came to be known: its declared length, its length as sent, or its
// length after it was decompressed.
var errTooLarge = errors.New("role: the request body is larger than the server accepts")

// errIdle is the cause of a request ended because it made no progress.
var errIdle = errors.New("role: the transfer made no progress")

// deadlines moves the connection's deadlines forward each time bytes move, so a transfer that makes progress never times out and a
// stalled one does, and tells the idle watch that the transfer is alive.
type deadlines struct {
	rc    *http.ResponseController
	clock clock.Clock
	idle  time.Duration
	touch func()
	log   *slog.Logger
}

func (d deadlines) read() {
	note(d.log, "move the read deadline", d.rc.SetReadDeadline(d.clock.Now().Add(d.idle)))
	d.touch()
}

func (d deadlines) write() {
	note(d.log, "move the write deadline", d.rc.SetWriteDeadline(d.clock.Now().Add(d.idle)))
	d.touch()
}

// progressReader counts what a client sends and keeps the read deadline moving.
type progressReader struct {
	r io.Reader
	d deadlines
	n *atomic.Int64
}

func (p *progressReader) Read(b []byte) (int, error) {
	p.d.read()
	n, err := p.r.Read(b)
	p.n.Add(int64(n))
	return n, err
}

// trackReader remembers the first error that is not the end of the input, so the reason a request ended is known when Git, which
// only says its input ended badly, reports.
type trackReader struct {
	r   io.Reader
	err error
	// onTooLarge, when set, is called once when the body turns out to be over its limit.
	onTooLarge func()
}

func (t *trackReader) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	if err != nil && err != io.EOF && t.err == nil {
		t.err = err
		if t.onTooLarge != nil && isTooLarge(err) {
			t.onTooLarge()
		}
	}
	return n, err
}

// capReader fails with errTooLarge after left bytes, so a small body that inflates enormously is refused as a large one is.
type capReader struct {
	r    io.Reader
	left int64
}

func (c *capReader) Read(b []byte) (int, error) {
	if c.left <= 0 {
		var one [1]byte
		n, err := c.r.Read(one[:])
		switch {
		case n > 0:
			return 0, errTooLarge
		case err != nil:
			return 0, err
		}
		return 0, io.EOF
	}
	if int64(len(b)) > c.left {
		b = b[:c.left]
	}
	n, err := c.r.Read(b)
	c.left -= int64(n)
	return n, err
}

// inflate wraps a gzip body so that no more than limit bytes come out of it.
func inflate(r io.Reader, limit int64) (io.Reader, io.Closer, error) {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return nil, nil, err
	}
	return &capReader{r: gz, left: limit}, gz, nil
}

// streamWriter sends Git's output as it is produced, so progress reaches the client, counts it and keeps the write deadline
// moving. The first write is preceded by prefix, which is how an advertisement is introduced without committing the response
// before Git has said anything: a repository that cannot be read can still be answered with a status.
//
// Writes come from the goroutine that copies Git's output, and a message may be put in from another (see inject), so they are
// serialized.
type streamWriter struct {
	w      http.ResponseWriter
	d      deadlines
	log    *slog.Logger
	n      atomic.Int64
	prefix []byte
	tee    func([]byte)
	// boundary, when set, says whether everything written so far ended on a whole packet.
	boundary func() bool

	mu      sync.Mutex
	pending []byte
}

func (s *streamWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.d.write()
	if err := s.start(); err != nil {
		return 0, err
	}
	n, err := s.w.Write(p)
	s.n.Add(int64(n))
	if s.tee != nil {
		s.tee(p[:n])
	}
	if err == nil && s.pending != nil && s.boundary() {
		err = s.sendPending()
	}
	if err == nil {
		note(s.log, "flush", s.d.rc.Flush())
	}
	return n, err
}

// start writes the prefix once, before the first bytes.
func (s *streamWriter) start() error {
	if s.prefix == nil {
		return nil
	}
	prefix := s.prefix
	s.prefix = nil
	_, err := s.w.Write(prefix)
	s.n.Add(int64(len(prefix)))
	return err
}

func (s *streamWriter) sendPending() error {
	msg := s.pending
	s.pending = nil
	_, err := s.w.Write(msg)
	s.n.Add(int64(len(msg)))
	return err
}

// inject puts a whole packet into the output between two of Git's: at once when Git's output ends on a packet, and otherwise as
// soon as it does. It is how the reason a push was stopped reaches a client that is reading Git's own error. Without a way to know
// where packets end, it sends nothing.
func (s *streamWriter) inject(packet []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.boundary == nil || s.pending != nil {
		return
	}
	s.pending = packet
	if s.n.Load() > 0 && s.boundary() {
		note(s.log, "send a message into a push's answer", s.sendPending())
		note(s.log, "flush", s.d.rc.Flush())
	}
}

// watchIdle ends a transfer, by cancelling its context with errIdle, once nothing has moved for idle. It returns the function
// that says something moved, and the one that stops the watch. The clock says how long it has been and the pacer how often to look,
// so a test moves both by hand.
func watchIdle(ctx context.Context, cancel context.CancelCauseFunc, log *slog.Logger, clk clock.Clock, pacer wait.Pacer, idle time.Duration) (touch func(), stop func()) {
	var last atomic.Int64
	last.Store(clk.Now().UnixNano())
	watchCtx, stopWatch := context.WithCancel(ctx)
	task := spawn.Go(watchCtx, "git idle watch", func(c context.Context) error {
		return wait.EveryOn(c, pacer, max(idle/4, time.Millisecond), func(context.Context) {
			if clk.Since(time.Unix(0, last.Load())) >= idle {
				cancel(errIdle)
			}
		})
	})
	return func() { last.Store(clk.Now().UnixNano()) }, func() {
		stopWatch()
		if err := task.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			log.Error("the idle watch of a transfer ended badly", "error", err)
		}
	}
}
