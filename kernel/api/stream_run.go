package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// noBody refuses a body on a stream route: the stream is the answer, and what the client has to say goes in other requests. A request
// whose body is not known to be empty is refused too: one of unknown length (chunked, or HTTP/2 with no length) may carry bytes, and
// the credential of a Station is bound to an empty body, so the body must be established empty before it is bound.
func (p *pipe) noBody(_ context.Context) *Error {
	if p.r.ContentLength != 0 || len(p.r.TransferEncoding) > 0 {
		return badRequest("A stream takes no body. Send what the session needs in other requests.", nil)
	}
	return nil
}

// slots refuses the stream when the server is shutting down, and counts it against the caps of the caller and of the
// Organization (the StreamLimiter of the rate-limit hook). The slots are given back when the stream ends.
func (p *pipe) slots(ctx context.Context) *Error {
	select {
	case <-p.s.drain:
		return NewError("unavailable", "The server is shutting down. Reconnect.").WithRetryAfter(1 + p.rt.stream.ReconnectMS/1000)
	default:
	}
	sl, ok := p.s.cfg.Limiter.(StreamLimiter)
	if !ok {
		return nil
	}
	for _, key := range p.streamKeys() {
		release, d := sl.AcquireStream(ctx, key)
		if !d.Allowed {
			p.rq.hold.Release()
			return NewError("rate_limited", "Too many streams are open. Close one or try again later.").WithRetryAfter(int(d.RetryAfter.Seconds()) + 1)
		}
		p.rq.hold.add(release)
	}
	return nil
}

func (p *pipe) streamKeys() []RateKey {
	var keys []RateKey
	if !p.principal.IsZero() {
		keys = append(keys, RateKey{Caller: p.principal.ID.String()})
	}
	if !p.org.IsZero() {
		keys = append(keys, RateKey{Caller: p.principal.ID.String(), Organization: p.org.ID().String()})
	}
	return keys
}

// streamRun is one open stream.
type streamRun struct {
	s   *Server
	p   *pipe
	w   http.ResponseWriter
	rc  *http.ResponseController
	ctx context.Context
	// authCtx is ctx with the kind of credential the route accepts, for asking the Authenticator again.
	authCtx  context.Context
	st       *Stream
	opened   time.Time
	lastSent time.Time
	lastTest time.Time
	// verified is when the caller was last checked again with success; failures counts the checks that could not be made in a
	// row; unsure says the check in progress could not be made.
	verified time.Time
	failures int
	unsure   bool
	finished chan error
	// handlerDone is closed when the handler has returned, whatever way it ended.
	handlerDone chan struct{}
	ticks       chan struct{}
	writeErr    error
}

// stream runs an accepted stream: it opens the answer, starts the handler, and then, in this goroutine, writes events as they
// come, a heartbeat when it is quiet, and the close when the stream ends for any reason. One record is passed to the Auditor when it
// opens and one when it closes.
func (s *Server) stream(w http.ResponseWriter, r *http.Request, rq *reqState, p *pipe) *response {
	rc := http.NewResponseController(w)
	// The class's read deadline was for the headers of an ordinary request; a stream is read by nobody and must not be cut by it.
	if err := rc.SetReadDeadline(time.Time{}); err != nil && !errors.Is(err, http.ErrNotSupported) {
		s.cfg.Logger.LogAttrs(r.Context(), slog.LevelDebug, "read deadline", slog.Any("error", err))
	}
	ctx, cancel := context.WithCancelCause(r.Context())
	defer cancel(nil)
	spec := p.rt.stream
	run := &streamRun{
		s: s, p: p, w: w, rc: rc, ctx: ctx, authCtx: withBearer(withCredential(ctx, p.rt.op.Credential), p.rt.op.Bearer), st: newStream(ctx, cancel, spec, s.cfg.Clock), opened: s.cfg.Clock.Now(),
		finished: make(chan error, 1), handlerDone: make(chan struct{}), ticks: make(chan struct{}),
	}
	run.lastSent, run.lastTest, run.verified = run.opened, run.opened, run.opened
	run.open(rq)
	call := &StreamCall{Call: p.newCall(), scope: p.scope, caller: p.caller(), rec: p.s.cfg.Recorder, unit: p.unit(), inOrg: p.rt.op.Scope == "organization"}
	// The slots stay counted until the handler has returned, not until the connection ends: a handler that ignores the end of
	// the stream still occupies what it was counted for.
	rq.hold.retain()
	handler := spawn.Go(ctx, "api-stream-handler", func(ctx context.Context) error {
		defer close(run.handlerDone)
		defer rq.hold.Release()
		return p.rt.bind.serve(ctx, call, run.st)
	})
	supervisor := spawn.Go(ctx, "api-stream-supervisor", func(ctx context.Context) error {
		run.finished <- handler.Wait(ctx)
		return nil
	})
	pacer := spawn.Go(ctx, "api-stream-pacer", run.pace)
	reason := run.loop()
	cancel(endCause(reason))
	run.finish(reason)
	run.close(rq, reason)
	run.awaitHandler(r.Context())
	// The supervisor and the pacer end with the context, so they are waited for; the handler is not (it may be ignoring the
	// context), and a panic of it was already seen by the supervisor.
	for _, task := range []*spawn.Task{supervisor, pacer} {
		if err := task.Wait(r.Context()); err != nil {
			s.cfg.Logger.LogAttrs(r.Context(), slog.LevelDebug, "stream task", slog.String("task", task.Name()), slog.Any("error", err))
		}
	}
	return &response{status: http.StatusOK, streamed: true}
}

// awaitHandler gives a handler that was told to stop a bounded time (Config.StreamGrace) to return. One that does not is a
// leak: it is counted (Metrics.ObserveStreamLeak), logged, and the connection is closed. Its slots stay counted until it returns.
func (run *streamRun) awaitHandler(ctx context.Context) {
	select {
	case <-run.handlerDone:
		return
	default:
	}
	if run.s.grace(run.handlerDone) {
		return
	}
	run.s.cfg.Metrics.ObserveStreamLeak(run.p.rt.op.ID)
	run.s.cfg.Logger.LogAttrs(ctx, slog.LevelError, "stream handler ignored the end of its stream", slog.String("request_id", run.p.rq.id), slog.String("operation", run.p.rt.op.ID))
	conn, _, err := run.rc.Hijack()
	if err != nil {
		return
	}
	if err := conn.Close(); err != nil {
		run.s.cfg.Logger.LogAttrs(ctx, slog.LevelDebug, "closing a leaked stream", slog.Any("error", err))
	}
}

func (run *streamRun) open(rq *reqState) {
	h := run.w.Header()
	h.Set("Content-Type", "text/event-stream")
	setFixedHeaders(h, rq, run.s.doc.ResponseHeaders())
	h.Set("X-Accel-Buffering", "no")
	h.Set("X-Request-Id", rq.id)
	run.w.WriteHeader(http.StatusOK)
	run.write([]byte("retry: " + strconv.Itoa(run.p.rt.stream.ReconnectMS) + "\n\n"))
	run.audit(rq, AuditRecord{Outcome: "opened", Phase: "open"})
}

func (run *streamRun) audit(rq *reqState, rec AuditRecord) {
	rec.RequestID, rec.OperationID, rec.Method = rq.id, run.p.rt.op.ID, rq.method
	who, org := rq.who()
	rec.Principal, rec.Organization, rec.Status, rec.At = who, org, http.StatusOK, run.s.cfg.Clock.Now()
	if err := run.s.cfg.Auditor.Record(run.ctx, rec); err != nil {
		run.s.cfg.Logger.LogAttrs(run.ctx, slog.LevelError, "audit failed", slog.String("request_id", rq.id), slog.Any("error", err))
	}
}

func (run *streamRun) close(rq *reqState, reason string) {
	rq.streamReason = reason
	run.audit(rq, AuditRecord{Outcome: "closed", Phase: "close", Reason: reason, Duration: run.s.cfg.Clock.Since(run.opened)})
}

// pace wakes the loop every heartbeat interval, by the server's Pause (so a test decides when).
func (run *streamRun) pace(ctx context.Context) error {
	every := time.Duration(run.p.rt.stream.HeartbeatMS) * time.Millisecond
	for {
		if err := run.s.cfg.Pause(ctx, every); err != nil {
			return fmt.Errorf("the heartbeat of the stream ended: %w", err)
		}
		select {
		case run.ticks <- struct{}{}:
		case <-ctx.Done():
			return nil
		}
	}
}

// loop writes what the handler sends until the stream ends, and returns why.
func (run *streamRun) loop() string {
	for {
		select {
		case f := <-run.st.frames:
			if !run.write(f) {
				return run.writeReason()
			}
		case <-run.ticks:
			if reason := run.tick(); reason != "" {
				return reason
			}
		case err := <-run.finished:
			return run.handlerEnded(err)
		case <-run.s.drain:
			return ReasonShutdown
		case <-run.ctx.Done():
			return run.cancelReason()
		}
	}
}

// handlerEnded says why the stream ends when the handler has returned: it is complete, or it failed. What it sent before it
// returned is written first.
func (run *streamRun) handlerEnded(err error) string {
	// A handler that returned because the stream was already ending (a slow reader, say) did not end it: the cause did.
	if run.ctx.Err() != nil {
		return run.cancelReason()
	}
	for {
		select {
		case f := <-run.st.frames:
			if !run.write(f) {
				return run.writeReason()
			}
			continue
		default:
		}
		break
	}
	var panicked *spawn.PanicError
	switch {
	case err == nil || errors.Is(err, context.Canceled) && run.ctx.Err() != nil:
		return ReasonCompleted
	case errors.As(err, &panicked):
		run.s.cfg.Logger.LogAttrs(run.ctx, slog.LevelError, "stream handler panicked", slog.String("request_id", run.p.rq.id), slog.String("stack", string(panicked.Stack)))
	default:
		run.s.cfg.Logger.LogAttrs(run.ctx, slog.LevelError, "stream handler failed", slog.String("request_id", run.p.rq.id), slog.Any("error", err))
	}
	return ReasonHandlerFailed
}

func (run *streamRun) cancelReason() string {
	var c endCause
	if errors.As(context.Cause(run.ctx), &c) {
		return string(c)
	}
	return ReasonClientGone
}

func (run *streamRun) writeReason() string {
	var c endCause
	if errors.As(context.Cause(run.ctx), &c) {
		return string(c)
	}
	var netErr net.Error
	if errors.As(run.writeErr, &netErr) && netErr.Timeout() {
		return ReasonWriteTimeout
	}
	return ReasonClientGone
}

// tick runs at each heartbeat interval: it ends an idle stream, checks the caller again when it is time, and sends a heartbeat
// when nothing has been sent for the interval. It returns the reason the stream must end, or "".
func (run *streamRun) tick() string {
	spec := run.p.rt.stream
	clk := run.s.cfg.Clock
	if clk.Since(run.st.lastActive()) >= time.Duration(spec.IdleMS)*time.Millisecond {
		return ReasonIdle
	}
	if clk.Since(run.lastTest) >= time.Duration(spec.RecheckMS)*time.Millisecond {
		run.lastTest = clk.Now()
		if reason := run.verify(); reason != "" {
			return reason
		}
	}
	if clk.Since(run.lastSent) >= time.Duration(spec.HeartbeatMS)*time.Millisecond && !run.write([]byte(": heartbeat\n\n")) {
		return run.writeReason()
	}
	return ""
}

// verify runs the re-check and bounds how long a stream may go on without one that succeeded: a stream that could not be checked
// Config.StreamRecheckFailures times in a row, or for Config.StreamUnverifiedMax, is closed with ReasonUnverified, a reason the
// client may retry at once, so an outage of the identity service cannot keep a revoked caller connected for ever.
func (run *streamRun) verify() string {
	run.unsure = false
	if reason := run.recheck(); reason != "" {
		return reason
	}
	now := run.s.cfg.Clock.Now()
	if !run.unsure {
		run.failures, run.verified = 0, now
		return ""
	}
	run.failures++
	if run.failures >= run.s.cfg.StreamRecheckFailures || now.Sub(run.verified) >= run.s.cfg.StreamUnverifiedMax {
		return ReasonUnverified
	}
	return ""
}

// recheck asks again what was asked when the stream was accepted, in the same order: is the credential still accepted and still
// the same caller's, is the Organization still here and active, and does the Authorizer still allow it. An answer of "no" ends
// the stream; a failure to ask (the identity service is down) does not, and is logged, because the stream was allowed when it
// opened and an outage must not disconnect everyone.
func (run *streamRun) recheck() string {
	if run.p.rt.op.Auth == "none" {
		return ""
	}
	if reason := run.recheckIdentity(); reason != "" || run.unsure {
		return reason
	}
	org, reason := run.recheckOrganization()
	if reason != "" || run.unsure {
		return reason
	}
	return run.recheckAccess(org)
}

// recheckIdentity asks whether the credential is still accepted, and is still the same caller's, bound the same way.
func (run *streamRun) recheckIdentity() string {
	p := run.p
	if rc, ok := p.s.cfg.Authenticator.(StationStreamRechecker); ok && p.rt.op.Credential == CredentialStation {
		return run.identityHolds(rc.RecheckStationStream(run.authCtx, p.r, p.principal))
	}
	who, err := p.s.cfg.Authenticator.Authenticate(run.authCtx, p.r)
	switch {
	case errors.Is(err, ErrUnauthenticated) || err == nil && (who.IsZero() || who != p.principal):
		return ReasonIdentityRevoked
	case err != nil:
		run.askFailed("authenticate", err)
	}
	return ""
}

// identityHolds is the answer of a recheck of a Station's credential (StationStreamRechecker): the stream ends when it is refused.
func (run *streamRun) identityHolds(err error) string {
	switch {
	case errors.Is(err, ErrUnauthenticated):
		return ReasonIdentityRevoked
	case err != nil:
		run.askFailed("authenticate", err)
	}
	return ""
}

// recheckOrganization asks whether the Organization is still here and active.
func (run *streamRun) recheckOrganization() (tenancy.Organization, string) {
	p := run.p
	if p.rt.op.Scope != "organization" {
		return tenancy.Organization{}, ""
	}
	org, err := p.s.cfg.Organizations.Organization(run.ctx, p.values["path:organization"])
	switch {
	case errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNotHere):
		return org, ReasonOrganizationUnavailable
	case err != nil:
		run.askFailed("organization", err)
	case org.IsZero() || org.State() != tenancy.Active:
		return org, ReasonOrganizationUnavailable
	}
	return org, ""
}

// recheckAccess asks the Authorizer again.
func (run *streamRun) recheckAccess(org tenancy.Organization) string {
	p := run.p
	err := p.s.cfg.Authorizer.Authorize(run.ctx, AuthzRequest{Principal: p.principal, OperationID: p.rt.op.ID, Method: p.rt.op.Method, Permission: p.rt.op.Permission, Safety: p.rt.op.Safety, Organization: org})
	switch {
	case errors.Is(err, ErrDenied):
		return ReasonAccessRevoked
	case err != nil:
		run.askFailed("authorize", err)
	}
	return ""
}

func (run *streamRun) askFailed(what string, err error) {
	run.unsure = true
	run.s.cfg.Logger.LogAttrs(run.ctx, slog.LevelWarn, "stream recheck failed", slog.String("request_id", run.p.rq.id), slog.String("check", what), slog.Any("error", err))
}

// write sends bytes and flushes them, with a write deadline from the contract (in real time: the clock of the server may be
// a fake one). It returns false when the client cannot be written to.
func (run *streamRun) write(b []byte) bool {
	// The time of the send is taken before the write, so a reader that sees the bytes cannot see an older time.
	run.lastSent = run.s.cfg.Clock.Now()
	if dl, ok := deadlineIn(run.ctx, time.Duration(run.p.rt.stream.WriteTimeoutMS)*time.Millisecond); ok {
		if err := run.rc.SetWriteDeadline(dl); err != nil && !errors.Is(err, http.ErrNotSupported) {
			run.writeErr = err
			return false
		}
	}
	if _, err := run.w.Write(b); err != nil {
		run.writeErr = err
		return false
	}
	if err := run.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		run.writeErr = err
		return false
	}
	return true
}

// deadlineIn is the real-time instant d from now, taken from a context so no code reads the wall clock directly.
func deadlineIn(ctx context.Context, d time.Duration) (time.Time, bool) {
	c, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	return c.Deadline()
}

// finish tells the client why the stream is ending, when it can still hear: the close event, or for a shutdown the reconnect event
// with how long to wait. The write is best effort.
func (run *streamRun) finish(reason string) {
	switch reason {
	case ReasonClientGone, ReasonWriteTimeout:
		return
	case ReasonShutdown:
		ms := run.p.rt.stream.ReconnectMS
		run.write([]byte(fmt.Sprintf("retry: %d\nevent: reconnect\ndata: {\"reason\":%q,\"retry_ms\":%d}\n\n", ms, reason, ms)))
	default:
		run.write([]byte(fmt.Sprintf("event: close\ndata: {\"reason\":%q}\n\n", reason)))
	}
}
