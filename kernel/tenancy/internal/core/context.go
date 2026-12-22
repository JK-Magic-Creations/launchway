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

// Inside says whether the context is one the door (or global work) gave to a function: a transaction is open, and opening another is
// refused (ErrNested). A part whose answer needs a transaction of its own asks it first, so that it refuses such a call always and not
// only when its memory has no answer.
func Inside(ctx context.Context) bool { return inside(ctx) }

// isolationKey carries the isolation level of the transaction a running door opened.
type isolationKey struct{}

func withIsolation(ctx context.Context, level Isolation) context.Context {
	return context.WithValue(ctx, isolationKey{}, level)
}

// ReadsCommitted says the context is one the door gave to a function that runs in a READ COMMITTED transaction: each statement
// of it sees everything committed before the statement began. A REPEATABLE READ or SERIALIZABLE transaction sees one snapshot,
// taken by its first statement, to its end, so what it reads may be older than any time the caller can name; a context the door
// did not give says nothing, and is false too. A part that must not act on what has since changed (keys that were destroyed) reads
// only when this is true.
func ReadsCommitted(ctx context.Context) bool {
	level, ok := ctx.Value(isolationKey{}).(Isolation)
	return ok && level == ReadCommitted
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
