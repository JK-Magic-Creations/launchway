package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// An answer often says what the caller may do next, such as whether they may start a run of what they are shown. That is a question to
// the Authorizer, and asking it from a handler would be asked while the handler's unit holds a connection of the pool, although the
// Authorizer may need a connection of its own (when its memory of the rights is not trusted): under load the two wait for each other.
// So the handler's operation declares which operations it asks about (AlsoAsks), the server asks before the unit opens, and the handler
// reads the answers (May).

// AlsoAsks has the server answer, for every request of the operation bound as operationID, whether its caller could call each of the
// asked operations of the same Organization. It is called after the handler is bound; the server refuses, when it is made, an asked
// operation that is not one of the module's own inside an Organization. It is a function of the kernel, not a method of Registry.
func AlsoAsks(r *Registry, operationID string, asked ...string) error {
	b, ok := r.bindings[operationID]
	if !ok || b.module != r.module || b.scope != "organization" || b.stream || len(asked) == 0 {
		return fmt.Errorf("%w: operation %s cannot ask about others: bind its handler first, inside an Organization", ErrRegistry, operationID)
	}
	b.asks = append(b.asks, asked...)
	return nil
}

// AlsoHolds has the server answer, for every request of the operation bound as operationID, whether its caller holds each of the
// permissions in the Organization of the call: for a kernel part whose answer shows more to a caller who holds more than the
// operation's own permission. It is asked before the unit opens, as AlsoAsks is, and read with Holds. It is called after the handler
// is bound; the server refuses, when it is made, a permission that is not in the contract's catalogue. It is a function of the
// kernel, not a method of Registry.
func AlsoHolds(r *Registry, operationID string, permissions ...string) error {
	b, ok := r.bindings[operationID]
	if !ok || b.module != r.module || b.scope != "organization" || b.stream || len(permissions) == 0 {
		return fmt.Errorf("%w: operation %s cannot ask about permissions: bind its handler first, inside an Organization", ErrRegistry, operationID)
	}
	b.holds = append(b.holds, permissions...)
	return nil
}

// Holds says whether the caller of the call holds the permission in the Organization of the call, as the server answered it before
// the unit of the call opened: the Authorizer is asked for the operation that is served, with this permission in place of its own. It
// is false for a permission the call's operation did not declare with AlsoHolds. It is a function, not a method of the call, so a
// module handed a call does not reach it.
func Holds(c *Call, permission string) bool { return c.holds[permission] }

// May says whether the caller of the call could call the operation, as the server answered it before the unit of the call opened. It is
// false for an operation the call's own operation did not declare with AlsoAsks.
func May(c *Call, operationID string) bool { return c.may[operationID] }

// asked answers the questions the route's operation declared. Each is decided as the door would decide the asked operation itself, from
// that operation's own rules: whether it takes a token at all, whether it changes something (nothing is changed in an Organization that
// is not active), whether it is a decision (which a tool never settles), and what the Authorizer says of its permission. A question that
// is answered no is not a denial and is recorded nowhere.
func (p *pipe) asked(ctx context.Context) *Error {
	for _, op := range p.rt.asks {
		may, err := p.couldCall(ctx, op)
		if err != nil {
			return NewError("unavailable", "The request could not be authorised. Try again.").WithCause(err).WithRetryAfter(1)
		}
		if p.may == nil {
			p.may = map[string]bool{}
		}
		p.may[op.ID] = may
	}
	for _, permission := range p.rt.holds {
		err := p.s.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: p.principal, OperationID: p.rt.op.ID, Method: p.rt.op.Method, Permission: permission, Safety: p.rt.op.Safety, Organization: p.org, MCP: p.mcp})
		if err != nil && !errors.Is(err, ErrDenied) {
			return NewError("unavailable", "The request could not be authorised. Try again.").WithCause(err).WithRetryAfter(1)
		}
		if p.holds == nil {
			p.holds = map[string]bool{}
		}
		p.holds[permission] = err == nil
	}
	return nil
}

func (p *pipe) couldCall(ctx context.Context, op contract.Operation) (bool, error) {
	switch {
	case p.principal.actor().Via == entry.ViaToken && !op.Bearer,
		!op.Safe() && p.org.State() != tenancy.Active,
		p.mcp && op.Safety == contract.SafetyDecision:
		return false, nil
	}
	err := p.s.cfg.Authorizer.Authorize(ctx, AuthzRequest{Principal: p.principal, OperationID: op.ID, Method: op.Method, Permission: op.Permission, Safety: op.Safety, Organization: p.org, MCP: p.mcp})
	if errors.Is(err, ErrDenied) {
		return false, nil
	}
	return err == nil, err
}
