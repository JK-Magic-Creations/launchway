package core

import (
	"context"

	"github.com/google/uuid"
)

// Caller is who asked for a piece of the installation's work, as the installation's trail names them: the kind of actor and
// its id, and the operation and request it was asked in. The records part sets it with the actor and the call (entry.WithActor,
// entry.WithCall), so the trail names the same caller the ledger does; nothing else sets it.
type Caller struct {
	// Kind is the kind of actor, in the ledger's words: "system", "operator", "person" and the others.
	Kind string
	// Ref is the actor's id; zero for the system.
	Ref uuid.UUID
	// Operation and Request name the call: the operation of the API or the kind of a job, and the request id or the job id.
	Operation, Request string
}

type callerKey struct{}

// WithCaller returns a context that carries who is asking for the installation's work.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// callerFrom is the caller a context carries, and whether it carries one.
func callerFrom(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(Caller)
	return c, ok
}

// cellEntryFor is the entry of a piece of the installation's work in the name of the caller the context carries: the system when
// it carries no caller at all (the server's own start-up) or names the system (a job), an operator by its id. A caller of no
// kind is not taken for the system: the system is named, never assumed. The call, when there is one, is in the facts (operation and request), so
// the trail says which request or which job asked. Any other actor may not work on the installation: ErrNotOperator.
func cellEntryFor(ctx context.Context, e CellEntry) (CellEntry, error) {
	c, ok := callerFrom(ctx)
	if !ok {
		return e, nil
	}
	switch c.Kind {
	case cellActorSystem:
		e.ActorKind = cellActorSystem
	case cellActorOperator:
		if c.Ref == uuid.Nil {
			return CellEntry{}, ErrNotOperator
		}
		e.ActorKind, e.OperatorRef = cellActorOperator, c.Ref
	default:
		return CellEntry{}, ErrNotOperator
	}
	if c.Operation == "" && c.Request == "" {
		return e, nil
	}
	facts := make(map[string]any, len(e.Facts)+2)
	for k, v := range e.Facts {
		facts[k] = v
	}
	if c.Operation != "" {
		facts["operation"] = c.Operation
	}
	if c.Request != "" {
		facts["request"] = c.Request
	}
	e.Facts = facts
	return e, nil
}
