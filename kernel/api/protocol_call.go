package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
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
	bodyLimit int64
	guard     *guard
	method    string

	mu      sync.Mutex
	answers map[string]bool
}

// Route is the name of the route the request matched.
func (c *ProtocolCall) Route() string { return c.route.Name }

// Param is a parameter of the address ({name} or {name...}), "" when the route has none by that name. {org} is the Organization's slug.
func (c *ProtocolCall) Param(name string) string { return c.params[name] }

// RequestID is the id of the request, as sent back in X-Request-Id.
func (c *ProtocolCall) RequestID() string { return c.id }

// Anonymous says the request carried no credential: the route allows it, and the handler must decide what an anonymous caller may do.
func (c *ProtocolCall) Anonymous() bool { return c.who.IsZero() }

// OrganizationID is the id of the Organization the address names, the zero id for a route that names none.
func (c *ProtocolCall) OrganizationID() uuid.UUID {
	if c.org.IsZero() {
		return uuid.Nil
	}
	return c.org.ID()
}

// Allowed asks the Authorizer, outside any unit, whether the caller holds a permission the route lists (ProtocolRoute.Permission and
// Permissions) in the Organization of the address. An anonymous caller holds none, and a permission the route did not list is not held.
func (c *ProtocolCall) Allowed(ctx context.Context, permission string) (bool, error) {
	if !c.route.lists(permission) {
		return false, nil
	}
	return c.holds(ctx, permission)
}

// Reask is Allowed with the Authorizer asked afresh: for a handler that is about to make lasting what arrived in a body, or over a
// time, since the door asked. A caller removed meanwhile, or a token revoked, no longer holds the permission. Like every question it
// is asked outside any unit: an Authorizer reads in a transaction of its own, which cannot be opened inside another (ErrUnitOpen).
func (c *ProtocolCall) Reask(ctx context.Context, permission string) (bool, error) {
	if err := c.guard.openUnit(); err != nil {
		return false, err
	}
	c.guard.closeUnit()
	c.mu.Lock()
	delete(c.answers, permission)
	c.mu.Unlock()
	return c.Allowed(ctx, permission)
}

// holds is Allowed for a permission the route lists: the answer is asked once for a call, so a handler's questions and the door's own
// are the one answer, and an Authorizer that fails is never taken for a denial.
func (c *ProtocolCall) holds(ctx context.Context, permission string) (bool, error) {
	if c.who.IsZero() || c.org.IsZero() {
		return false, nil
	}
	c.mu.Lock()
	held, asked := c.answers[permission]
	c.mu.Unlock()
	if asked {
		return held, nil
	}
	ctx, cancel := context.WithTimeout(ctx, c.door.limits.UnitTimeout)
	defer cancel()
	err := c.door.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: c.who, OperationID: "protocol/" + c.door.cfg.Module + "/" + c.route.Name,
		Method: c.method, Permission: permission, Safety: c.safety(), Organization: c.org})
	switch {
	case errors.Is(err, ErrDenied):
		held = false
	case err == nil:
		held = true
	default:
		return false, err
	}
	c.mu.Lock()
	c.answers[permission] = held
	c.mu.Unlock()
	return held, nil
}

// safety is what the Authorizer is told the request does: a DELETE destroys, a GET or a HEAD reads unless its route says it changes
// data, and every other method changes.
func (c *ProtocolCall) safety() string {
	switch {
	case c.method == http.MethodDelete:
		return contract.SafetyDestructive
	case safeMethod(c.method) && !c.route.ChangesData:
		return contract.SafetyRead
	}
	return contract.SafetyChange
}

// Read runs fn in a short read-only unit of the module, for the Organization of the address and in the caller's name. No body moves while
// it runs, and fn opens no unit of its own.
func (c *ProtocolCall) Read(ctx context.Context, fn func(ctx context.Context, u *work.Unit) error) error {
	return c.unit(ctx, true, fn)
}

// Write runs fn in a short unit of the module that may change things, for a permission the route lists: the door asks the Authorizer
// for it first (once for a call), and the unit does not open for a caller who does not hold it (ErrDenied). What the unit changed is
// recorded in the ledger with the caller named, in the same transaction, or nothing commits. An anonymous call has none
// (ErrProtocolAnonymous), nor has a route that is public to read (ErrProtocolReadOnly); a permission the route does not list is
// ErrProtocolPermission. A GET or a HEAD changes nothing (ErrProtocolReadOnly) unless its route says it does
// (ProtocolRoute.ChangesData). It may run again when the database asks for it, so what it does is of the unit and nothing else.
func (c *ProtocolCall) Write(ctx context.Context, permission string, fn func(ctx context.Context, u *work.Unit) error) error {
	switch {
	case c.route.Anonymous, safeMethod(c.method) && !c.route.ChangesData:
		return ErrProtocolReadOnly
	case !c.route.lists(permission):
		return fmt.Errorf("%w: %q", ErrProtocolPermission, permission)
	case c.who.IsZero():
		return ErrProtocolAnonymous
	}
	held, err := c.holds(ctx, permission)
	switch {
	case err != nil:
		return err
	case !held:
		return ErrDenied
	}
	return c.unit(ctx, false, fn)
}

func (c *ProtocolCall) unit(ctx context.Context, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	switch {
	case c.org.IsZero():
		return ErrProtocolNoOrganization
	case !readOnly && c.who.IsZero():
		return ErrProtocolAnonymous
	}
	if err := c.guard.openUnit(); err != nil {
		return err
	}
	defer c.guard.closeUnit()
	ctx, cancel := context.WithTimeout(ctx, c.door.limits.UnitTimeout)
	defer cancel()
	return door.Org(ctx, c.door.cfg.Organizations.Scope(c.org), readOnly, c.door.cfg.Recorder, door.Unit{Module: c.door.cfg.Module, Checker: c.door.cfg.Units, Clock: c.door.cfg.Clock}, c.caller(),
		func(ctx context.Context, _ tenancy.Tx, u *work.Unit) (bool, error) { return false, fn(ctx, u) })
}

// caller is who asked and through which request, as the ledger names them: nil for an anonymous caller, whose work is a read that records nothing.
func (c *ProtocolCall) caller() *door.Caller {
	if c.who.IsZero() {
		return nil
	}
	return &door.Caller{Actor: c.who.actor(), Call: entry.Call{Operation: "protocol/" + c.door.cfg.Module + "/" + c.route.Name, Method: c.method, Request: c.id}}
}

// LimitBody narrows the most bytes of body the request may carry, below what the route allows. It never widens it. A second goroutine of
// the handler that calls it while another moves a byte is refused (ErrConcurrentUse).
func (c *ProtocolCall) LimitBody(n int64) error { return c.guard.narrow(n) }

// Refuse answers with the module's own refusal for the kind, for a handler that decided a request is not to be served.
func (c *ProtocolCall) Refuse(w http.ResponseWriter, r *http.Request, kind ProtocolRefusalKind) {
	c.door.cfg.Refuse(w, withoutCredential(r), ProtocolRefusal{Kind: kind, Status: kind.status(), Anonymous: c.who.IsZero(), Route: c.route.Name, RequestID: c.id})
}

// Fail answers a failure of the handler's work without telling the client anything of it: a body too large, a rate limit, an Organization
// that is suspended, a deadline and a refusal of the Authorizer have an answer of their own, and anything else is an internal error that
// the log keeps with the request id. A request whose transfer was cut for its time or rate is not answered here: the door answers it as
// too slow once the handler has returned.
func (c *ProtocolCall) Fail(w http.ResponseWriter, r *http.Request, err error) {
	if (errors.Is(err, ErrProtocolTooSlow) || c.guard.cut()) && !c.guard.started() {
		return
	}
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
	c.door.cfg.Refuse(w, withoutCredential(r), ProtocolRefusal{Kind: kind, Status: kind.status(), Anonymous: c.who.IsZero(), Route: c.route.Name, RequestID: c.id, RetryAfter: retry})
}
