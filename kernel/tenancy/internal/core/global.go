package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// Phase says which end of a piece of global work an Event records.
type Phase string

// The phases of global work.
const (
	// Began is recorded before the work runs. If it cannot be recorded the work does not run.
	Began Phase = "began"
	// Ended is recorded after the work, with how it went.
	Ended Phase = "ended"
)

// Event is the record of one use of global work, shaped for the audit trail the events part will keep: when, where, why,
// about whom, how it ended. The events part is not built yet; Recorder is the seam it will fill.
type Event struct {
	// At is the time on the cell's clock.
	At time.Time
	// Cell is the name of the cell that did the work.
	Cell string
	// Reason is the one constant string the caller gave for the work, such as "organization.create".
	Reason string
	// Phase is Began or Ended.
	Phase Phase
	// Subject is the Organization the work is about, the zero id when it is about none (a listing).
	Subject uuid.UUID
	// Failed is true on an Ended event when the work did not complete. The error is not recorded: it may carry data.
	Failed bool
}

// Recorder takes the events of global work. An implementation must not call back into the tenancy part.
type Recorder interface {
	// Record keeps one event. When it fails for a Began event the work does not run.
	Record(ctx context.Context, e Event) error
}

// MemoryRecorder is a Recorder that keeps events in memory: the test double for the events part, and a way to see what
// global work a program did.
type MemoryRecorder struct {
	mu     sync.Mutex
	events []Event
	// Err, when set, is returned by Record instead of keeping the event.
	Err error
}

// Record keeps the event, or returns Err.
func (m *MemoryRecorder) Record(_ context.Context, e Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Err != nil {
		return m.Err
	}
	m.events = append(m.events, e)
	return nil
}

// Events returns a copy of the events kept so far, in order.
func (m *MemoryRecorder) Events() []Event {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Event(nil), m.events...)
}

// Global runs fn in a transaction that is bound to no Organization and records why. It is for the few kernel operations
// that belong to the installation as a whole: making an Organization, listing them for an operator, sweeping the rows of
// a deleted one. It can neither read nor write a walled table (the database shows it none of their rows), so it cannot be
// used to reach an Organization's data; what it can reach is the table of Organizations and the catalogue.
//
// Every use leaves two events (Began, Ended) with the reason, and an architecture rule allows the call only in a short
// pinned list of kernel packages (see quality/rules.json, rule global-work). reason must be a constant that names the
// operation, not text built from input.
func Global(ctx context.Context, cell *Cell, reason string, fn func(ctx context.Context, tx data.DBTX) error) error {
	return cell.global(ctx, reason, uuid.Nil, false, fn)
}

// global is Global with the Organization the work is about and the choice of a read-only transaction.
func (c *Cell) global(ctx context.Context, reason string, subject uuid.UUID, readOnly bool, fn func(ctx context.Context, tx data.DBTX) error) error {
	if c == nil {
		return ErrNoCell
	}
	if inside(ctx) {
		return ErrNested
	}
	if reason == "" {
		return ErrNoReason
	}
	if err := c.record(ctx, reason, Began, subject, false); err != nil {
		return fmt.Errorf("tenancy: global work %q was not recorded and did not run: %w", reason, err)
	}
	err := c.poolFor(readOnly).InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: readOnly}, func(ctx context.Context, tx data.DBTX) error { return fn(markInside(ctx), tx) })
	// The end is recorded even when the caller's context has ended: the work may have committed.
	if rerr := c.record(context.WithoutCancel(ctx), reason, Ended, subject, err != nil); rerr != nil {
		return errors.Join(err, fmt.Errorf("tenancy: the end of global work %q was not recorded: %w", reason, rerr))
	}
	return err
}

func (c *Cell) record(ctx context.Context, reason string, phase Phase, subject uuid.UUID, failed bool) error {
	return c.recorder.Record(ctx, Event{At: c.clock.Now(), Cell: c.name, Reason: reason, Phase: phase, Subject: subject, Failed: failed})
}
