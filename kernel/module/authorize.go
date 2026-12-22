package module

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ErrAuthorize means the module's question of a permission could not be answered: the server gave the module no way to ask, or the
// actor of the unit is not a principal that holds permissions (the system, by way of a job).
var ErrAuthorize = errors.New("module: the permission cannot be asked")

// LateAuthorizer is the server's Authorizer as the modules are given it: they start before the identity part that decides exists, so
// the server hands them this and sets the real one when it is made. Until then a question is answered with an error, never with yes.
type LateAuthorizer struct {
	mu sync.Mutex
	a  api.Authorizer
}

// Set gives the late authorizer the one it answers with. It may be called once: a second call is refused, so that nothing replaces the
// authorizer modules were given a way to ask.
func (l *LateAuthorizer) Set(a api.Authorizer) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.a != nil {
		return fmt.Errorf("%w: the authorizer was set already", ErrAuthorize)
	}
	if a == nil {
		return fmt.Errorf("%w: no authorizer was given", ErrAuthorize)
	}
	l.a = a
	return nil
}

// Authorize is the answer of the Authorizer that was set, and an error before one was.
func (l *LateAuthorizer) Authorize(ctx context.Context, req api.AuthzRequest) error {
	l.mu.Lock()
	a := l.a
	l.mu.Unlock()
	if a == nil {
		return fmt.Errorf("%w: the server has no authorizer yet", ErrAuthorize)
	}
	return a.Authorize(ctx, req)
}

// Authorize asks whether the actor of the unit holds a permission in the unit's Organization, as the door asks it of a caller: true when
// it does, false when the Authorizer refuses it. It is answered in the unit's own transaction (api.AuthzRequest.Within), so it needs no
// connection beside the unit's. A unit whose actor is the system (a job) holds none, and the question is an error.
func (k *Kit) Authorize(ctx context.Context, u *work.Unit, permission string) (bool, error) {
	a := u.Actor()
	if err := k.canAsk(a); err != nil {
		return false, err
	}
	org, err := work.OrganizationOf(u)
	if err != nil {
		return false, err
	}
	return k.ask(ctx, a, org, u, permission)
}

// AuthorizeFor is Authorize for work whose unit is over: it asks for the actor and the Organization (by its slug) that the unit had, which the
// caller kept as values, so a module need not hold a unit past its end. Asked just before a change that no transaction can hold, such as a
// push to Git, it says what the actor holds then. Inside a unit it is refused, always and not only when the answer is in nobody's memory:
// there Authorize is the question.
func (k *Kit) AuthorizeFor(ctx context.Context, a entry.Actor, organization, permission string) (bool, error) {
	if err := k.canAsk(a); err != nil {
		return false, err
	}
	if tenancy.Inside(ctx) {
		return false, fmt.Errorf("%w: module %s asks with AuthorizeFor inside a unit of work, where Authorize is the question", ErrAuthorize, k.name)
	}
	org, err := k.orgs.Organization(ctx, organization)
	if err != nil {
		return false, fmt.Errorf("the Organization of the unit: %w", err)
	}
	return k.ask(ctx, a, org, nil, permission)
}

// canAsk refuses a question of a module that was given no way to ask, and one about an actor that holds no permissions.
func (k *Kit) canAsk(a entry.Actor) error {
	if k.authz == nil || k.orgs == nil {
		return fmt.Errorf("%w: the server gave module %s no way to ask", ErrAuthorize, k.name)
	}
	if a.Kind == entry.ActorSystem || a.Ref == uuid.Nil {
		return fmt.Errorf("%w: the actor is the system", ErrAuthorize)
	}
	return nil
}

func (k *Kit) ask(ctx context.Context, a entry.Actor, org tenancy.Organization, within *work.Unit, permission string) (bool, error) {
	err := k.authz.Authorize(ctx, api.AuthzRequest{
		Principal:   principalOf(a, org),
		OperationID: "module/" + k.name, Method: "UNIT", Permission: permission, Safety: "read", Organization: org, Within: within,
	})
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, api.ErrDenied):
		return false, nil
	}
	return false, err
}

// principalOf is the principal the door would have made of the actor of a unit in the Organization: bound to it, as the credential of a
// member's session or a token of the Organization is. An operator is bound to none.
func principalOf(a entry.Actor, org tenancy.Organization) api.Principal {
	p := api.Principal{ID: a.Ref, Kind: a.Kind, Via: a.Via, OnBehalfOf: a.OnBehalfOf, TokenRef: a.TokenRef}
	if a.Kind != entry.ActorOperator {
		p.Organization = org.ID().String()
	}
	return p
}
