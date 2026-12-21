package actor_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// A member acts in their own name and session; a queued notice is delivered in the operator's name it was queued in, or else the
// system's.
func TestTheActorsAreTheOnesNamed(t *testing.T) {
	member, session, operator := uuid.New(), uuid.New(), uuid.New()
	for name, c := range map[string]struct {
		got  entry.Actor
		want entry.Actor
	}{
		"a member":    {got: of(actor.Member(t.Context(), member, session), t), want: entry.Actor{Kind: entry.ActorPerson, Ref: member, Via: entry.ViaSession, TokenRef: session}},
		"an operator": {got: of(actor.Queued(t.Context(), operator), t), want: entry.Actor{Kind: entry.ActorOperator, Ref: operator, Via: entry.ViaSession}},
		"a Station":   {got: of(actor.Station(t.Context(), member), t), want: entry.Actor{Kind: entry.ActorStation, Ref: member, Via: entry.ViaStation}},
		"the system":  {got: of(actor.Queued(t.Context(), uuid.Nil), t), want: entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob}},
		"a join":      {got: of(actor.Enrollment(t.Context()), t), want: entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaCell}},
		"the host":    {got: of(actor.Host(t.Context()), t), want: entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaCell}},
		"a token":     {got: of(actor.Token(t.Context(), entry.ActorAgent, member, session), t), want: entry.Actor{Kind: entry.ActorAgent, Ref: member, Via: entry.ViaToken, TokenRef: session}},
		"a role":      {got: of(actor.Role(t.Context(), member, session), t), want: entry.Actor{Kind: entry.ActorRole, Ref: member, Via: entry.ViaRole, TokenRef: session}},
	} {
		if c.got != c.want {
			t.Errorf("%s: %+v, want %+v", name, c.got, c.want)
		}
	}
}

func of(ctx context.Context, t *testing.T) entry.Actor {
	t.Helper()
	a, ok := entry.ActorFrom(ctx)
	if !ok {
		t.Fatal("no actor")
	}
	return a
}
