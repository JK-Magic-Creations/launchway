package core

import (
	"context"

	"github.com/google/uuid"
)

// organizationKey is the context key of the Organization's id.
type organizationKey struct{}

// WithScope returns a context that carries the id of the scope's Organization, so a log line or an audit record made
// further down can say whom the work was for. It carries the id and nothing more: there is no way to get a Scope back
// out of a context.
func WithScope(ctx context.Context, scope Scope) context.Context {
	return withOrganization(ctx, scope.org.id)
}

func withOrganization(ctx context.Context, id uuid.UUID) context.Context {
	return context.WithValue(ctx, organizationKey{}, id)
}

// OrganizationIDFromContext returns the id of the Organization a context was marked with. It is for logging and audit
// only: the answer is whatever the caller up the stack set, not something that was checked here, so authorisation must
// never use it. The id cannot be turned into a Scope; functions take the Scope they work for as a parameter. An
// architecture rule (scope-from-context) allows the call only in the tenancy part, the observability part, the events
// part and the test helpers.
func OrganizationIDFromContext(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(organizationKey{}).(uuid.UUID)
	return id, ok && id != uuid.Nil
}

// insideKey marks a context that belongs to a running door: a transaction is open and holds a connection.
type insideKey struct{}

func markInside(ctx context.Context) context.Context {
	return context.WithValue(ctx, insideKey{}, true)
}

// inside says whether the context was given to a function by the door (or by global work).
func inside(ctx context.Context) bool {
	v, ok := ctx.Value(insideKey{}).(bool)
	return ok && v
}

// refusingKey marks the context a participant is handed to say whether an Organization may be deleted.
type refusingKey struct{}

func markRefusing(ctx context.Context) context.Context {
	return context.WithValue(ctx, refusingKey{}, true)
}

// refusing says whether the context is one a participant was handed to say whether an Organization may be deleted: its
// reads run on the write pool (read-only), never on the read login, which may connect to a copy that lags behind.
func refusing(ctx context.Context) bool {
	v, ok := ctx.Value(refusingKey{}).(bool)
	return ok && v
}
