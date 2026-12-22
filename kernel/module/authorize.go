package module

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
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
	a  api.UnitAuthorizer
}

// Set gives the late authorizer the one it answers with. It may be called once: a second call is refused, so that nothing replaces the
// authorizer modules were given a way to ask.
func (l *LateAuthorizer) Set(a api.UnitAuthorizer) error {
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
	a, err := l.given()
	if err != nil {
		return err
	}
	return a.Authorize(ctx, req)
}

// AuthorizeIn is its answer to a question inside a unit, and an error before one was set.
func (l *LateAuthorizer) AuthorizeIn(ctx context.Context, u *work.Unit, req api.AuthzRequest) error {
	a, err := l.given()
	if err != nil {
		return err
	}
	return a.AuthorizeIn(ctx, u, req)
}

// MemberHolds is its answer about a member, and an error before one was set or when it does not say.
func (l *LateAuthorizer) MemberHolds(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error) {
	a, err := l.given()
	if err != nil {
		return false, err
	}
	m, ok := a.(api.MemberAuthorizer)
	if !ok {
		return false, fmt.Errorf("%w: the server's authorizer does not say what a member holds", ErrAuthorize)
	}
	return m.MemberHolds(ctx, u, member, permission)
}

func (l *LateAuthorizer) given() (api.UnitAuthorizer, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.a == nil {
		return nil, fmt.Errorf("%w: the server has no authorizer yet", ErrAuthorize)
	}
	return l.a, nil
}

// Authorize asks whether the actor of the unit holds a permission in the unit's Organization, as the door asks it of a caller: true when
// it does, false when the Authorizer refuses it. It is answered in the unit's own transaction (api.UnitAuthorizer), so it needs no
// connection beside the unit's. A unit whose actor is the system (a job) holds none, and the question is an error.
func (k *Kit) Authorize(ctx context.Context, u *work.Unit, permission string) (bool, error) {
	a := u.Actor()
	if err := k.canAsk(a, permission); err != nil {
		return false, err
	}
	org, err := work.OrganizationOf(u)
	if err != nil {
		return false, err
	}
	return held(k.authz.AuthorizeIn(ctx, u, k.question(a, org, permission)))
}

// MemberHolds asks whether an active member of the unit's Organization holds a permission by their role, whoever the actor of the unit is: what
// rests on another's consent (an approval, say) asks it when the consent is used, so it falls with the member's role. The answer is no for an id
// that is no member. It is answered in the unit's own transaction.
func (k *Kit) MemberHolds(ctx context.Context, u *work.Unit, member uuid.UUID, permission string) (bool, error) {
	m, ok := k.authz.(api.MemberAuthorizer)
	if !ok {
		return false, fmt.Errorf("%w: the server gave module %s no way to ask what a member holds", ErrAuthorize, k.name)
	}
	return m.MemberHolds(ctx, u, member, permission)
}

// AuthorizeFor is Authorize for work whose unit is over: it asks for the actor and the Organization (by its slug) that the unit had, which the
// caller kept as values, so a module need not hold a unit past its end. Asked just before a change that no transaction can hold, such as a
// push to Git, it says what the actor holds then. Inside a unit it is refused, always and not only when the answer is in nobody's memory:
// there Authorize is the question.
func (k *Kit) AuthorizeFor(ctx context.Context, a entry.Actor, organization, permission string) (bool, error) {
	if err := k.canAsk(a, permission); err != nil {
		return false, err
	}
	if tenancy.Inside(ctx) {
		return false, fmt.Errorf("%w: module %s asks with AuthorizeFor inside a unit of work, where Authorize is the question", ErrAuthorize, k.name)
	}
	org, err := k.orgs.Organization(ctx, organization)
	if err != nil {
		return false, fmt.Errorf("the Organization of the unit: %w", err)
	}
	return held(k.authz.Authorize(ctx, k.question(a, org, permission)))
}

// canAsk refuses a question of a module that was given no way to ask, one its manifest does not name (Manifest.Asks), and one about an actor
// that holds no permissions.
func (k *Kit) canAsk(a entry.Actor, permission string) error {
	if k.authz == nil || k.orgs == nil {
		return fmt.Errorf("%w: the server gave module %s no way to ask", ErrAuthorize, k.name)
	}
	if !k.set.asks(k.name, permission) {
		return fmt.Errorf("%w: the manifest of module %s does not say that it asks for %s", ErrAuthorize, k.name, permission)
	}
	if a.Kind == entry.ActorSystem || a.Ref == uuid.Nil {
		return fmt.Errorf("%w: the actor is the system", ErrAuthorize)
	}
	return nil
}

// question is what the Authorizer is asked for the actor. One who came in through the tools endpoint is asked about as the door asks: as the
// holder of the token the endpoint was called with (Via mcp is how the trail tells it, no credential of its own), and marked as MCP, so that
// the rule for agents sees it.
// A permission whose use is a decision (Manifest.Decisions, of any module) is asked for as one.
func (k *Kit) question(a entry.Actor, org tenancy.Organization, permission string) api.AuthzRequest {
	safety := contract.SafetyRead
	if k.set.isDecision(permission) {
		safety = contract.SafetyDecision
	}
	return api.AuthzRequest{
		Principal:   principalOf(a, org),
		OperationID: "module/" + k.name, Method: "UNIT", Permission: permission, Safety: safety, Organization: org,
		MCP: a.Via == entry.ViaMCP,
	}
}

// held is the Authorizer's answer as a module is given it: a refusal is no, and a failure stays one.
func held(err error) (bool, error) {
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
	if p.Via == entry.ViaMCP {
		p.Via = entry.ViaToken
	}
	if a.Kind != entry.ActorOperator {
		p.Organization = org.ID().String()
	}
	return p
}
