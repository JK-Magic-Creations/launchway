// Package actortest puts a test actor and a test call in a context, as the part that authenticates a caller does, so the test of a
// part that records what it changes (through an entry.Recorder) can call it the way a request would. It is a test helper: the
// import rule "test helpers are for test files only" keeps every package outside internal/testlib from importing it in code that
// is not a test, so no product code can act in a name it made up.
package actortest

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// Operation is the operation of the call a test context carries.
const Operation = "test.call"

// User returns ctx carrying a person who signed in with a session, and a call of their own whose request id is request.
func User(ctx context.Context, person, request uuid.UUID) context.Context {
	return stamp(ctx, entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}, request)
}

// Token returns ctx carrying a service that came in with the token named by token, and a call whose request id is request.
func Token(ctx context.Context, service, token, request uuid.UUID) context.Context {
	return stamp(ctx, entry.Actor{Kind: entry.ActorService, Ref: service, Via: entry.ViaToken, TokenRef: token}, request)
}

func stamp(ctx context.Context, a entry.Actor, request uuid.UUID) context.Context {
	ctx = entry.WithActor(ctx, a)
	return entry.WithCall(ctx, entry.Call{Operation: Operation, Method: "test", Request: request.String()})
}
