package actortest_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// Each helper puts the actor the test names, and a call with the request id it names, in the context.
func TestTheHelpersPutTheActorAndTheCallTheTestNames(t *testing.T) {
	person, service, token, operator, request := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	station, key := uuid.New(), uuid.New()
	cases := []struct {
		name string
		ctx  context.Context
		want entry.Actor
	}{
		{"user", actortest.User(t.Context(), person, request), entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}},
		{"token", actortest.Token(t.Context(), service, token, request), entry.Actor{Kind: entry.ActorService, Ref: service, Via: entry.ViaToken, TokenRef: token}},
		{"operator", actortest.Operator(t.Context(), operator, request), entry.Actor{Kind: entry.ActorOperator, Ref: operator, Via: entry.ViaToken}},
		{"station", actortest.Station(t.Context(), station, key.String(), request), entry.Actor{Kind: entry.ActorStation, Ref: station, Via: entry.ViaStation, TokenRef: key}},
	}
	for _, c := range cases {
		a, ok := entry.ActorFrom(c.ctx)
		if !ok || a != c.want {
			t.Errorf("%s: the context carries %+v (%v), want %+v", c.name, a, ok, c.want)
		}
		call, ok := entry.CallFrom(c.ctx)
		if !ok || call.Operation != actortest.Operation || call.Request != request.String() {
			t.Errorf("%s: the call is %+v (%v)", c.name, call, ok)
		}
	}
}

// The job helper puts the system acting by way of the job in the context, with the job's kind and id as its call, as the job
// server does for a handler.
func TestTheJobHelperPutsTheSystemByWayOfTheJob(t *testing.T) {
	job := uuid.New()
	ctx := actortest.Job(t.Context(), "part.work", job)
	a, ok := entry.ActorFrom(ctx)
	if !ok || a != (entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob}) {
		t.Errorf("the context carries %+v (%v)", a, ok)
	}
	call, ok := entry.CallFrom(ctx)
	if !ok || call.Operation != "part.work" || call.Method != entry.ViaJob || call.Request != job.String() {
		t.Errorf("the call is %+v (%v)", call, ok)
	}
}
