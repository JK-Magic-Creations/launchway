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

// Station returns ctx carrying a Station that signed its request with the key version whose reference is tokenRef (the text of the
// reference, as the unit's actor carries it), and a call whose request id is request. A tokenRef that is not an id is kept as the nil
// reference, which no key version has, so the Station's check refuses the call.
func Station(ctx context.Context, station uuid.UUID, tokenRef string, request uuid.UUID) context.Context {
	ref := uuid.Nil
	if parsed, err := uuid.Parse(tokenRef); err == nil {
		ref = parsed
	}
	return stamp(ctx, entry.Actor{Kind: entry.ActorStation, Ref: station, Via: entry.ViaStation, TokenRef: ref}, request)
}

// Operator returns ctx carrying an operator of the installation, signed in with a token, and a call whose request id is request:
// who may work on the installation as a whole (begin the deletion of an Organization, sweep it).
func Operator(ctx context.Context, operator, request uuid.UUID) context.Context {
	return stamp(ctx, entry.Actor{Kind: entry.ActorOperator, Ref: operator, Via: entry.ViaToken}, request)
}

// Job returns ctx carrying the system acting by way of a job of the kind, whose id is the request: what the job server puts in the
// context of a handler, for a test that runs a part's job handler without the server.
func Job(ctx context.Context, kind string, job uuid.UUID) context.Context {
	ctx = entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	return entry.WithCall(ctx, entry.Call{Operation: kind, Method: entry.ViaJob, Request: job.String()})
}

// As returns ctx carrying the actor as the test gives it whole, for a credential the other helpers do not make (an item of a Station, a
// deploy key), and a call whose request id is request.
func As(ctx context.Context, actor entry.Actor, request uuid.UUID) context.Context {
	return stamp(ctx, actor, request)
}

func stamp(ctx context.Context, a entry.Actor, request uuid.UUID) context.Context {
	ctx = entry.WithActor(ctx, a)
	return entry.WithCall(ctx, entry.Call{Operation: Operation, Method: "test", Request: request.String()})
}
