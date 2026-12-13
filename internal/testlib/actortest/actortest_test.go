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
	person, service, token, request := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cases := []struct {
		name string
		ctx  context.Context
		want entry.Actor
	}{
		{"user", actortest.User(t.Context(), person, request), entry.Actor{Kind: entry.ActorPerson, Ref: person, Via: entry.ViaSession}},
		{"token", actortest.Token(t.Context(), service, token, request), entry.Actor{Kind: entry.ActorService, Ref: service, Via: entry.ViaToken, TokenRef: token}},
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
