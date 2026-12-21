package api

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/internal/door"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ProtocolCall is what the door decided of a request, and what its handler may do with it. Every unit it opens is bound to the
// Organization the address names, which the handler cannot change or name.
type ProtocolCall struct {
	door      *protocolDoor
	route     *protocolRoute
	params    map[string]string
	id        string
	who       Principal
	org       tenancy.Organization
	open      atomic.Bool
	bodyLimit int64
	guard     *guard
}

// Route is the name of the route the request matched.
func (c *ProtocolCall) Route() string { return c.route.Name }

// Param is a parameter of the address ({name} or {name...}), "" when the route has none by that name. {org} is the Organization's slug.
func (c *ProtocolCall) Param(name string) string { return c.params[name] }

// RequestID is the id of the request, as sent back in X-Request-Id.
func (c *ProtocolCall) RequestID() string { return c.id }

// Anonymous says the request carried no credential: the route allows it, and the handler must decide what an anonymous caller may do.
func (c *ProtocolCall) Anonymous() bool { return c.who.IsZero() }

// Caller is the id of the principal the credential stands for, empty for an anonymous call.
func (c *ProtocolCall) Caller() string {
	if c.who.IsZero() {
		return ""
	}
	return c.who.ID.String()
}

// OrganizationID is the id of the Organization the address names, the zero id for a route that names none.
func (c *ProtocolCall) OrganizationID() uuid.UUID {
	if c.org.IsZero() {
		return uuid.Nil
	}
	return c.org.ID()
}

// Allowed asks the Authorizer, outside any unit, whether the caller holds a permission the route may ask (ProtocolRoute.Permissions) in the
// Organization of the address. An anonymous caller holds none, and a permission the route did not list is not held.
func (c *ProtocolCall) Allowed(ctx context.Context, permission string) (bool, error) {
	if c.who.IsZero() || c.org.IsZero() || !contains(c.route.Permissions, permission) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.door.limits.UnitTimeout)
	defer cancel()
	err := c.door.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: c.who, OperationID: "protocol/" + c.door.cfg.Module + "/" + c.route.Name,
		Method: c.guard.method, Permission: permission, Safety: transportSafety(c.guard.method), Organization: c.org})
	if errors.Is(err, ErrDenied) {
		return false, nil
	}
	return err == nil, err
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Read runs fn in a short read-only unit of the module, for the Organization of the address and in the caller's name. No body moves while
// it runs, and fn opens no unit of its own.
func (c *ProtocolCall) Read(ctx context.Context, fn func(ctx context.Context, u *work.Unit) error) error {
	return c.unit(ctx, true, fn)
}

// Write runs fn in a short unit of the module that may change things: what it changed is recorded in the ledger with the caller named, in
// the same transaction, or nothing commits. An anonymous call has none (ErrProtocolAnonymous). It may run again when the database asks
// for it, so what it does is of the unit and nothing else.
func (c *ProtocolCall) Write(ctx context.Context, fn func(ctx context.Context, u *work.Unit) error) error {
	return c.unit(ctx, false, fn)
}

func (c *ProtocolCall) unit(ctx context.Context, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	switch {
	case c.org.IsZero():
		return ErrProtocolNoOrganization
	case !readOnly && c.who.IsZero():
		return ErrProtocolAnonymous
	case !c.open.CompareAndSwap(false, true):
		return ErrUnitOpen
	}
	defer c.open.Store(false)
	ctx, cancel := context.WithTimeout(ctx, c.door.limits.UnitTimeout)
	defer cancel()
	var caller *door.Caller
	if !c.who.IsZero() {
		caller = &door.Caller{Actor: c.who.actor(), Call: entry.Call{Operation: "protocol/" + c.door.cfg.Module + "/" + c.route.Name, Method: c.guard.method, Request: c.id}}
	}
	return door.Org(ctx, c.door.cfg.Organizations.Scope(c.org), readOnly, c.door.cfg.Recorder, door.Unit{Module: c.door.cfg.Module, Checker: c.door.cfg.Units, Clock: c.door.cfg.Clock}, caller,
		func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) { return false, fn(ctx, u) })
}

// LimitBody narrows the most bytes of body the request may carry, below what the route allows. It never widens it.
func (c *ProtocolCall) LimitBody(n int64) {
	if n >= 0 && n < c.bodyLimit {
		c.bodyLimit = n
	}
}

// Refuse answers with the module's own refusal for the kind, for a handler that decided a request is not to be served.
func (c *ProtocolCall) Refuse(w http.ResponseWriter, r *http.Request, kind ProtocolRefusalKind) {
	c.door.cfg.Refuse(w, r, ProtocolRefusal{Kind: kind, Status: kind.status(), Anonymous: c.who.IsZero(), Route: c.route.Name, RequestID: c.id})
}

// Fail answers a failure of the handler's work without telling the client anything of it: a body too large, a rate limit, an Organization
// that is suspended, a deadline and a refusal of the Authorizer have an answer of their own, and anything else is an internal error that
// the log keeps with the request id.
func (c *ProtocolCall) Fail(w http.ResponseWriter, r *http.Request, err error) {
	var limited RateLimited
	kind := RefusedInternal
	var retry time.Duration
	switch {
	case errors.Is(err, ErrBodyTooLarge):
		kind = RefusedTooLarge
	case errors.As(err, &limited):
		kind, retry = RefusedRateLimited, limited.RetryAfter
	case errors.Is(err, tenancy.ErrSuspended), errors.Is(err, tenancy.ErrGone):
		kind = RefusedUnavailable
	case errors.Is(err, context.DeadlineExceeded):
		kind = RefusedTimeout
	case errors.Is(err, ErrDenied):
		kind = RefusedForbidden
	}
	if kind == RefusedInternal {
		c.door.cfg.Logger.LogAttrs(r.Context(), slog.LevelError, "a protocol request failed", slog.String("request_id", c.id), slog.String("route", c.route.Name), slog.Any("error", err))
	}
	c.door.cfg.Refuse(w, r, ProtocolRefusal{Kind: kind, Status: kind.status(), Anonymous: c.who.IsZero(), Route: c.route.Name, RequestID: c.id, RetryAfter: retry})
}

// guard is the writer a handler is given: it moves a byte only while no unit of the call is open and the request has not ended, renews the
// connection's write deadline for each byte, and remembers whether an answer was started.
type guard struct {
	d      *protocolDoor
	w      http.ResponseWriter
	call   *ProtocolCall
	method string
	rc     *http.ResponseController

	mu    sync.Mutex
	ended bool
	began bool
}

func newGuard(d *protocolDoor, w http.ResponseWriter, call *ProtocolCall, method string) *guard {
	g := &guard{d: d, w: w, call: call, method: method, rc: http.NewResponseController(w)}
	call.guard = g
	return g
}

// end makes the writer and the body refuse everything: the request is over, whatever the handler's goroutine still does.
func (g *guard) end() {
	g.mu.Lock()
	g.ended = true
	g.mu.Unlock()
}

func (g *guard) started() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.began
}

// errRequestEnded says the handler wrote or read after the request was over.
var errRequestEnded = errors.New("api: the protocol request has ended")

func (g *guard) Header() http.Header { return g.w.Header() }

func (g *guard) WriteHeader(status int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.ended || g.call.open.Load() || g.began {
		return
	}
	g.began = true
	g.w.WriteHeader(status)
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
	g.began = true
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

// guardBody is the request body a handler reads: bounded, idle-timed, and shut while a unit is open.
type guardBody struct {
	g    *guard
	in   io.ReadCloser
	read int64
}

func (b *guardBody) Read(p []byte) (int, error) {
	b.g.mu.Lock()
	ended, open, limit := b.g.ended, b.g.call.open.Load(), b.g.call.bodyLimit
	b.g.mu.Unlock()
	switch {
	case ended:
		return 0, errRequestEnded
	case open:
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

func (b *guardBody) Close() error { return b.in.Close() }
