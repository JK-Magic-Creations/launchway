// Package actor is the one place of the identity part that names who acts for the ledger: a member a passkey ceremony has just
// verified, before any session exists, and, when a queued notice is delivered, the name it was queued in. An architecture rule
// (actor-context in quality/rules.json) keeps entry.WithActor to this package within the identity part, and another (actor-queued)
// keeps Queued to the delivery of notices, kernel/access/internal/notice, which names only the name stored with a queued notice.
package actor

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// Member is the context of work done by a member: the ledger names them by the member id only.
func Member(ctx context.Context, member, session uuid.UUID) context.Context {
	return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorPerson, Ref: member, Via: entry.ViaSession, TokenRef: session})
}

// Station is the context of work a Station does before any request of its own is served: its join, which the ledger names it for
// as soon as it exists.
func Station(ctx context.Context, station uuid.UUID) context.Context {
	return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorStation, Ref: station, Via: entry.ViaStation})
}

// Queued is the context of the delivery of a notice to an Organization's ledger: the name the notice was queued in, an operator's
// when operator is not the zero id, else the system's.
func Queued(ctx context.Context, operator uuid.UUID) context.Context {
	if operator != uuid.Nil {
		return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorOperator, Ref: operator, Via: entry.ViaSession})
	}
	return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
}

// Enrollment is the context of the join of a role's replica, which has no credential before it is confirmed: the system acts, and
// the entry names the replica it made.
func Enrollment(ctx context.Context) context.Context {
	return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaCell})
}

// Token is the context of what the identity part records for an API token's holder without any request of its own: the count of what a
// token did in an hour. The ledger names the holder (a member, a service account or an agent) by its id and the token by its own.
func Token(ctx context.Context, kind entry.ActorKind, holder, token uuid.UUID) context.Context {
	return entry.WithActor(ctx, entry.Actor{Kind: kind, Ref: holder, Via: entry.ViaToken, TokenRef: token})
}

// Host is the context of what the host's own command does, with no request and no person: the system acts, and the entry names the
// token the command made.
func Host(ctx context.Context) context.Context {
	return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaCell})
}

// Role is the context of what the identity part records in the name of a role server's replica, which acts with the key it enrolled:
// the ledger names the replica by its id and the key version it signed with by a reference, never the key.
func Role(ctx context.Context, replica, keyRef uuid.UUID) context.Context {
	return entry.WithActor(ctx, entry.Actor{Kind: entry.ActorRole, Ref: replica, Via: entry.ViaRole, TokenRef: keyRef})
}
