package blob

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The defaults of a writer of a growing object.
const (
	// DefaultFlushInterval is how long written bytes wait before they are sent: what a reader may lag the writer by, and what a writer
	// that stops without flushing may lose.
	DefaultFlushInterval = 5 * time.Second
	// DefaultWriterPartSize is how many bytes make a writer send at once, without waiting for its interval.
	DefaultWriterPartSize = 1 << 20
)

// WriterConfig is how a writer of a growing object batches what it is given. Every field has a default; both are settings of the
// program that writes, not of the part.
type WriterConfig struct {
	// FlushInterval is how long written bytes wait before they are sent (DefaultFlushInterval).
	FlushInterval time.Duration
	// PartSize is how many bytes make the writer send at once (DefaultWriterPartSize). It is at most the part's MaxSegmentSize.
	PartSize int64
	// Pacer is the rhythm of the interval (wait.Real()).
	Pacer wait.Pacer
}

// GrowWriter writes a growing object for one holder of its lease: it gathers what it is given and sends it as one part when the
// interval passes or the part is full, renews the lease when there is nothing to send, and picks up after a lost answer from what the
// object says it holds. Write and Flush may be called from different goroutines; Run sends on the interval until its context ends.
type GrowWriter struct {
	s     *Service
	scope tenancy.Scope
	id    uuid.UUID
	cfg   WriterConfig
	renew time.Duration

	mu      sync.Mutex
	token   int64
	pending bytes.Buffer
	sent    int64     // what the object holds: the offset of the first pending byte
	last    time.Time // when the object last heard from this writer
	sum     hash.Hash
	failed  error

	sending sync.Mutex // one send at a time
}

// NewGrowWriter makes the writer of a growing object, for the holder of the lease.
func (s *Service) NewGrowWriter(scope tenancy.Scope, g Growing, lease Lease, cfg WriterConfig) (*GrowWriter, error) {
	if cfg.FlushInterval == 0 {
		cfg.FlushInterval = DefaultFlushInterval
	}
	if cfg.PartSize == 0 {
		cfg.PartSize = min(DefaultWriterPartSize, s.cfg.Grow.MaxSegmentSize)
	}
	if cfg.Pacer == nil {
		cfg.Pacer = wait.Real()
	}
	switch {
	case cfg.FlushInterval < 0:
		return nil, fmt.Errorf("%w: the flush interval of a writer is negative", ErrInvalid)
	case cfg.PartSize < 1 || cfg.PartSize > s.cfg.Grow.MaxSegmentSize:
		return nil, fmt.Errorf("%w: the part size of a writer is %d, not between 1 and %d", ErrInvalid, cfg.PartSize, s.cfg.Grow.MaxSegmentSize)
	case g.Size != 0:
		return nil, fmt.Errorf("%w: a writer starts an object that holds nothing", ErrInvalid)
	}
	return &GrowWriter{s: s, scope: scope, id: g.ID, cfg: cfg, renew: s.cfg.Grow.LeaseTTL / 3, token: lease.Token, sum: sha256.New(), last: s.now()}, nil
}

// Write gathers p; it sends at once when a whole part is gathered. A refusal of the object (its quota, its lease) is returned here
// and by every later call.
func (w *GrowWriter) Write(ctx context.Context, p []byte) error {
	w.mu.Lock()
	if w.failed != nil {
		err := w.failed
		w.mu.Unlock()
		return err
	}
	w.pending.Write(p)
	w.sum.Write(p)
	full := int64(w.pending.Len()) >= w.cfg.PartSize
	w.mu.Unlock()
	if full {
		return w.send(ctx, true)
	}
	return nil
}

// Flush sends what is gathered, in parts of at most PartSize. With nothing gathered it renews the lease once a third of it has passed
// since the last send.
func (w *GrowWriter) Flush(ctx context.Context) error { return w.send(ctx, false) }

// send sends what is gathered; with whole, only whole parts, keeping the rest for the interval.
func (w *GrowWriter) send(ctx context.Context, whole bool) error {
	w.sending.Lock()
	defer w.sending.Unlock()
	for {
		part, token, offset, ok, err := w.next(whole)
		if err != nil || !ok {
			return err
		}
		n := int64(len(part))
		got, err := w.s.Append(ctx, w.scope, w.id, token, offset, bytes.NewReader(part), n, store.SHA256Hex(part))
		if got, err = w.outcome(got, err, offset, n); err != nil {
			return err
		}
		w.mu.Lock()
		w.pending.Next(int(got.Received - w.sent))
		w.sent, w.last = got.Received, w.s.now()
		more := w.pending.Len() > 0
		w.mu.Unlock()
		if !more {
			return nil
		}
	}
}

// next is the part to send now and where it goes: none (ok false) when there is nothing to send and the lease needs no renewing.
func (w *GrowWriter) next(whole bool) (part []byte, token, offset int64, ok bool, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed != nil {
		return nil, 0, 0, false, w.failed
	}
	n := min(int64(w.pending.Len()), w.cfg.PartSize)
	if whole && n < w.cfg.PartSize {
		return nil, 0, 0, false, nil
	}
	if n == 0 && (whole || w.s.now().Sub(w.last) < w.renew) {
		return nil, 0, 0, false, nil
	}
	return bytes.Clone(w.pending.Bytes()[:n]), w.token, w.sent, true, nil
}

// outcome reads the answer to a send of n bytes at offset: a part the object already holds (the answer of an earlier send was lost)
// is a success; a refusal of the object fails the writer; a passing failure leaves the bytes for the next send.
func (w *GrowWriter) outcome(got Appended, err error, offset, n int64) (Appended, error) {
	var at *OffsetError
	switch {
	case errors.As(err, &at) && at.Received > offset && at.Received <= offset+n:
		return Appended{Received: at.Received}, nil
	case err != nil && !errors.Is(err, ErrBusy) && !errors.Is(err, store.ErrTemporary):
		w.fail(err)
		return Appended{}, err
	}
	return got, err
}

func (w *GrowWriter) fail(err error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed == nil {
		w.failed = err
	}
}

// Run sends what is gathered every FlushInterval until ctx ends. A send that fails for a passing reason is tried again at the next
// interval; one the object refuses ends Run with its error.
func (w *GrowWriter) Run(ctx context.Context) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	var failed error
	err := wait.EveryOn(ctx, w.cfg.Pacer, w.cfg.FlushInterval, func(ctx context.Context) {
		if ferr := w.Flush(ctx); ferr != nil && !errors.Is(ferr, ErrBusy) && !errors.Is(ferr, store.ErrTemporary) {
			failed = ferr
			stop()
		}
	})
	if failed != nil {
		return failed
	}
	return err
}

// Received is how many bytes the object holds of what this writer was given.
func (w *GrowWriter) Received() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.sent
}

// Commit sends what is left and commits the object with the size and digest of everything the writer was given.
func (w *GrowWriter) Commit(ctx context.Context) (Growing, error) {
	if err := w.Flush(ctx); err != nil {
		return Growing{}, err
	}
	w.mu.Lock()
	size, token, digest := w.sent, w.token, w.sum.Sum(nil)
	w.mu.Unlock()
	return w.s.CommitGrowing(ctx, w.scope, w.id, token, size, digest)
}
