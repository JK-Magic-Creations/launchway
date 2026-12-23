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

// deadlines moves the connection's deadlines forward each time bytes move, so a transfer that makes progress never times out on
// idleness and a stalled one does, and tells the idle watch that the transfer is alive. A deadline is never later than abs, the end
// of the request's total time, so a transfer that is slow but never still cannot outlast it either.
type deadlines struct {
	rc    *http.ResponseController
	clock clock.Clock
	idle  time.Duration
	abs   time.Time
	touch func()
	log   *slog.Logger
}

// next is the deadline for the next read or write: the idle time from now, or the end of the total time if that comes first.
func (d deadlines) next() time.Time {
	t := d.clock.Now().Add(d.idle)
	if !d.abs.IsZero() && d.abs.Before(t) {
		return d.abs
	}
	return t
}

func (d deadlines) read() {
	note(d.log, "move the read deadline", d.rc.SetReadDeadline(d.next()))
	d.touch()
}

func (d deadlines) write() {
	note(d.log, "move the write deadline", d.rc.SetWriteDeadline(d.next()))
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
}

func (t *trackReader) Read(b []byte) (int, error) {
	n, err := t.r.Read(b)
	if err != nil && err != io.EOF && t.err == nil {
		t.err = err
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
// What Git writes goes to tee first, and then to the client. A push's status is decoded from it whether or not the client can
// still be written to: a client that went away after refs were committed must not make the server lose what Git reported. When
// keep is set and the client cannot be written to, the output is read and dropped so that Git finishes what it began; without it, an
// error ends Git's work.
type streamWriter struct {
	w      http.ResponseWriter
	d      deadlines
	log    *slog.Logger
	n      atomic.Int64
	prefix []byte
	tee    func([]byte)
	keep   bool
	gone   bool
	// err is the first error of writing to the client.
	err error
}

func (s *streamWriter) Write(p []byte) (int, error) {
	if s.tee != nil {
		s.tee(p)
	}
	if s.gone {
		s.d.touch()
		return len(p), nil
	}
	s.d.write()
	if err := s.start(); err != nil {
		return s.lost(len(p), err)
	}
	n, err := s.w.Write(p)
	s.n.Add(int64(n))
	if err != nil {
		return s.lost(len(p), err)
	}
	note(s.log, "flush", s.d.rc.Flush())
	return n, nil
}

// lost handles a write to a client that failed.
func (s *streamWriter) lost(all int, err error) (int, error) {
	if s.err == nil {
		s.err = err
	}
	if !s.keep {
		return 0, err
	}
	s.gone = true
	note(s.log, "the client stopped receiving a push's answer", err)
	return all, nil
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

// How often a running transfer asks whether its caller may still go on, how long one answer may take, and how long
// it goes on after the last good answer when none comes, before it is ended as if the answer were no. That end is spread over
// accessSpread, so that the transfers of a server that has lost its database do not all end, and start again, at one moment.
const (
	accessEvery   = 500 * time.Millisecond
	accessTimeout = time.Second
	accessKept    = 30 * time.Second
	accessSpread  = 5 * time.Second
)

// watched is the rhythm of one question a running transfer is held to, and what it is ended with when no answer comes.
type watched struct {
	name                 string
	every, timeout, kept time.Duration
	unread               error
}

func accessWatch() watched {
	return watched{name: "git access watch", every: accessEvery, timeout: accessTimeout, kept: accessKept, unread: ErrAccessEnded}
}

func rulesWatch() watched {
	return watched{name: "git rules watch", every: judgeEvery, timeout: judgeTimeout, kept: judgeKept, unread: &Refusal{Message: msgRulesUnread}}
}

// watchAccess ends a transfer, by cancelling its context with ErrAccessEnded, once its caller may no longer make it: a member who was
// removed, a token that was revoked. A *Refusal, which is what a push that would no longer be allowed is answered with, ends it as itself.
// Access is decided before Git starts, and a clone can run for an hour after that. It returns the function that stops the watch.
func watchAccess(ctx context.Context, cancel context.CancelCauseFunc, log *slog.Logger, clk clock.Clock, pacer wait.Pacer, w watched, still func(context.Context) error) (stop func()) {
	if still == nil {
		return func() {}
	}
	watchCtx, stopWatch := context.WithCancel(ctx)
	good := clk.Now()
	kept := w.kept - time.Duration(good.UnixNano())%accessSpread // the moment it began draws its place in the spread
	task := spawn.Go(watchCtx, w.name, func(c context.Context) error {
		return wait.EveryOn(c, pacer, w.every, func(c context.Context) {
			ask, done := context.WithTimeout(c, w.timeout)
			defer done()
			err := still(ask)
			if refusal, ok := errors.AsType[*Refusal](err); ok {
				cancel(refusal)
				return
			}
			switch {
			case err == nil:
				good = clk.Now()
				return
			case c.Err() != nil:
				return
			case errors.Is(err, ErrAccessEnded):
				cancel(ErrAccessEnded)
				return
			case clk.Now().Sub(good) < kept:
				return
			}
			log.Error("a transfer is ended: whether it may go on could not be read", "watch", w.name, "error", err)
			cancel(w.unread)
		})
	})
	return func() {
		stopWatch()
		if err := task.Wait(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
			log.Error("a watch of a transfer ended badly", "watch", w.name, "error", err)
		}
	}
}

// guard ends a request when it should end, and makes sure that what it was blocked on ends with it. When ctx ends, or when gone is
// closed (the repository was deleted, which cancels the request), it moves the connection's read and write deadlines to the
// present, so a read of the client's body or a write of the answer that is blocked on a client that has stopped returns at once
// and the Runner, which kills the process when its context ends, is not held by a stream. It returns the function that stops the
// guard, which waits until it has stopped: after it returns the deadlines are the caller's again.
func guard(ctx context.Context, cancel context.CancelCauseFunc, gone <-chan struct{}, rc *http.ResponseController, clk clock.Clock, log *slog.Logger) func() {
	stopped := make(chan struct{})
	finished := make(chan struct{})
	var once sync.Once
	task := spawn.Go(ctx, "git guard", func(context.Context) error {
		defer close(finished)
		select {
		case <-stopped:
			return nil
		case <-gone:
			cancel(errDeleted)
		case <-ctx.Done():
		}
		now := clk.Now()
		note(log, "end a blocked read", rc.SetReadDeadline(now))
		note(log, "end a blocked write", rc.SetWriteDeadline(now))
		return nil
	})
	return func() {
		once.Do(func() { close(stopped) })
		<-finished
		if err := task.Wait(ctx); err != nil && ctx.Err() == nil {
			log.Error("the guard of a transfer ended badly", "error", err)
		}
	}
}
