package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The reasons a stream ends. The reason is the last thing the client is told (the close event), and it is written in the
// record of the close the Auditor is given.
const (
	// ReasonCompleted: the handler returned.
	ReasonCompleted = "completed"
	// ReasonHandlerFailed: the handler returned an error or panicked.
	ReasonHandlerFailed = "handler_failed"
	// ReasonSlowReader: more events were waiting than the contract's buffer holds.
	ReasonSlowReader = "slow_reader"
	// ReasonWriteTimeout: one write to the client took longer than the contract allows.
	ReasonWriteTimeout = "write_timeout"
	// ReasonClientGone: the client closed the connection.
	ReasonClientGone = "client_gone"
	// ReasonIdle: the handler sent nothing and said nothing for the contract's idle time.
	ReasonIdle = "idle"
	// ReasonIdentityRevoked: the credential is no longer accepted, or is now another caller's.
	ReasonIdentityRevoked = "identity_revoked"
	// ReasonOrganizationUnavailable: the Organization is gone, suspended, or no longer here.
	ReasonOrganizationUnavailable = "organization_unavailable"
	// ReasonAccessRevoked: the Authorizer no longer allows the caller what it allowed at the start.
	ReasonAccessRevoked = "access_revoked"
	// ReasonUnverified: the caller could not be checked again for too long (Config.StreamRecheckFailures consecutive failures or
	// Config.StreamUnverifiedMax without a successful check). The client may reconnect at once; the new stream is checked at accept.
	ReasonUnverified = "unverified"
	// ReasonShutdown: the server is shutting down; the client is told to reconnect.
	ReasonShutdown = "shutdown"
)

var (
	// ErrSlowReader is what Send returns when the client has not read enough: the buffer was full, and the stream is being closed.
	ErrSlowReader = errors.New("api: the client does not read events fast enough")
	// ErrStreamEnded is what Send returns once the stream has ended, for whatever reason: the handler should return.
	ErrStreamEnded = errors.New("api: the stream has ended")
	// ErrEventTooLarge is what Send returns for event data larger than the contract's max-event-bytes. Nothing was sent.
	ErrEventTooLarge = errors.New("api: the event is larger than the contract allows")
	// ErrUndeclaredEvent is what Send returns for an event name the contract does not list. Nothing was sent.
	ErrUndeclaredEvent = errors.New("api: the event is not one the contract declares")
)

// endCause is the cause a stream's context is cancelled with, so every part of the stream sees one reason.
type endCause string

func (c endCause) Error() string { return "stream ended: " + string(c) }

// StreamCall is what the handler of a streaming operation is given: the call (who, the parameters the contract declared). There
// is no transaction and no unit of work: a stream is long, and a transaction is not; the handler is given a unit for each piece of
// work with call.Work, which ends when the piece does.
type StreamCall struct {
	*Call

	scope  tenancy.Scope
	caller *door.Caller
	rec    entry.Recorder
	unit   door.Unit
	inOrg  bool
}

// OrganizationSlug is the slug of the Organization of the route; empty on a route that is not inside one.
func (c *StreamCall) OrganizationSlug() string {
	if !c.inOrg {
		return ""
	}
	return c.scope.Organization().Slug()
}

// ErrNoOrganization is what Work returns on a stream that is not inside an Organization: it has no transaction to open.
var ErrNoOrganization = errors.New("api: the route is not inside an Organization")

// Work runs fn with a unit of work in a transaction bound to the Organization of the route (read-only when asked), and ends the
// unit and the transaction when fn returns. It is the only way a stream handler reaches the database. A piece of work that is not
// read-only and changed something ends with one entry of the ledger, written in the same transaction by the door, as a change made
// by an ordinary request does; one that wrote a row and recorded nothing is refused (work.ErrUnrecorded) and rolls back.
func (c *StreamCall) Work(ctx context.Context, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	if !c.inOrg {
		return ErrNoOrganization
	}
	return door.Org(ctx, c.scope, readOnly, c.rec, c.unit, c.caller, func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
		return false, fn(ctx, u)
	})
}

// PartWork is Work for the stream of a kernel part (bound with HandleOrgStream by a part the server composes): the piece of work is
// given as a PartCall, which passes the unit's transaction and the Organization's Scope to the part's own functions, as HandlePart
// does for a request. It is a function, not a method of StreamCall, so that a module handed its StreamCall cannot reach it; it is
// not on the surface of a module, and the type it hands out is the one rule part-call keeps to the kernel parts.
func PartWork(ctx context.Context, c *StreamCall, readOnly bool, fn func(ctx context.Context, call *PartCall) error) error {
	if !c.inOrg {
		return ErrNoOrganization
	}
	return door.Org(ctx, c.scope, readOnly, c.rec, c.unit, c.caller, func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) {
		return false, fn(ctx, &PartCall{OrgCall: &OrgCall{Call: c.Call, Unit: u, scope: c.scope}, Tx: u.Tx(), Scope: c.scope})
	})
}

// Stream is the way a handler sends events. It is safe to call from several goroutines. The buffer is bounded by the
// contract (buffer-events): a client that does not read is disconnected, never waited for.
type Stream struct {
	spec   *contract.StreamSpec
	clk    clock.Clock
	frames chan []byte
	cancel context.CancelCauseFunc
	done   <-chan struct{}
	known  map[string]bool

	mu     sync.Mutex
	active time.Time
}

func newStream(ctx context.Context, cancel context.CancelCauseFunc, spec *contract.StreamSpec, clk clock.Clock) *Stream {
	known := map[string]bool{}
	for _, e := range spec.Events {
		known[e] = true
	}
	return &Stream{spec: spec, clk: clk, frames: make(chan []byte, spec.BufferEvents), cancel: cancel, done: ctx.Done(), known: known, active: clk.Now()}
}

// Send sends an event whose data is the JSON of data. It never blocks: when the client has fallen behind by more than the
// contract's buffer, the stream is closed with the reason slow_reader and Send returns ErrSlowReader. A handler that gets any
// error but ErrEventTooLarge or ErrUndeclaredEvent should return.
func (s *Stream) Send(event string, data any) error { return s.send("", event, data) }

// SendID is Send with an event id, which a client sends back as Last-Event-ID when it reconnects, so the handler can resume.
func (s *Stream) SendID(id, event string, data any) error { return s.send(id, event, data) }

func (s *Stream) send(id, event string, data any) error {
	select {
	case <-s.done:
		return ErrStreamEnded
	default:
	}
	if !s.known[event] {
		return fmt.Errorf("%w: %s", ErrUndeclaredEvent, event)
	}
	if id != "" && !safeHeader(id) {
		return fmt.Errorf("%w: the id has a character that cannot be sent", ErrUndeclaredEvent)
	}
	text, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("api: the event data cannot be written: %w", err)
	}
	if len(text) > s.spec.MaxEventBytes {
		return ErrEventTooLarge
	}
	var b strings.Builder
	if id != "" {
		b.WriteString("id: " + id + "\n")
	}
	b.WriteString("event: " + event + "\ndata: ")
	b.Write(text)
	b.WriteString("\n\n")
	s.Touch()
	select {
	case s.frames <- []byte(b.String()):
		return nil
	default:
		s.cancel(endCause(ReasonSlowReader))
		return ErrSlowReader
	}
}

// Touch says the session is alive without sending anything, so the idle time starts again: a handler that is waiting for the
// other half of an agent session calls it when that half checks in.
func (s *Stream) Touch() {
	now := s.clk.Now()
	s.mu.Lock()
	s.active = now
	s.mu.Unlock()
}

func (s *Stream) lastActive() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// HandleStream binds the handler of a streaming operation that is not inside an Organization (x-launchway-scope: global). The
// operation declares x-launchway-stream. The handler runs until it returns or the stream ends (its context is cancelled; it
// must watch the context, as a handler that does not is left running and logged). Whatever it returns, the stream is closed
// with a close event naming the reason.
func HandleStream(r *Registry, operationID string, fn func(ctx context.Context, call *StreamCall, st *Stream) error) error {
	return bindStream(r, operationID, "global", fn)
}

// HandleOrgStream binds the handler of a streaming operation inside an Organization. The caller was authenticated, the
// Organization found and the caller allowed to use it before the handler starts, and they are checked again every recheck-ms
// of the contract: when they no longer hold the stream ends.
func HandleOrgStream(r *Registry, operationID string, fn func(ctx context.Context, call *StreamCall, st *Stream) error) error {
	return bindStream(r, operationID, "organization", fn)
}

func bindStream(r *Registry, operationID, scope string, fn func(context.Context, *StreamCall, *Stream) error) error {
	if operationID == "" {
		return fmt.Errorf("%w: an operation id is needed", ErrRegistry)
	}
	if _, taken := r.bindings[operationID]; taken {
		return fmt.Errorf("%w: operation %s already has a handler", ErrRegistry, operationID)
	}
	r.bindings[operationID] = &binding{module: r.module, scope: scope, stream: true, serve: fn}
	return nil
}
