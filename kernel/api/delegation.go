package api

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
)

// A delegation is a person's word that one API token may decide in their name. The door only honours what the Authorizer answers about
// it: whether the request has one, asked early (perhaps), and, in the transaction of the change, whether it still stands (bound).
// Nothing a delegation allows is done before it is bound.

// SecretName is a secret by its store and key: names, never a value.
type SecretName struct {
	Store string `json:"store"`
	Key   string `json:"key"`
}

// Delegation is the delegation of one request. The Authorizer makes it and keeps Secrets current.
type Delegation struct {
	ID uuid.UUID
	// Secrets limits what a decision about a secret may name; empty for no limit but that a first grant needs one.
	Secrets []SecretName
	// Bound says the transaction of the change has read it again and holds it.
	Bound bool
	// Relied says the request is let through only by it: the caller's own rights or proof were not enough.
	Relied bool
}

// Delegator is an Authorizer that knows delegations.
type Delegator interface {
	// Delegation is the live delegation of the caller's token that covers the request, or nil.
	Delegation(ctx context.Context, req AuthzRequest) (*Delegation, error)
	// HoldsDelegation says the caller's token has a live delegation at all, in the Organization the token belongs to. The door asks it
	// first, so that a token with none is answered exactly as if there were no delegations.
	HoldsDelegation(ctx context.Context, caller Principal) (bool, error)
}

// FreshPasskeyFor is FreshPasskey for a decision about the secret of a store and a key; first says its target has no grant yet. A
// delegation that names secrets stands in only for one it names, and one that names none never for the first grant of a target.
func (c *Call) FreshPasskeyFor(within time.Duration, store, key string, first bool) error {
	d := c.delegation
	if d == nil || !d.Bound {
		return FreshPasskey(c, within)
	}
	if len(d.Secrets) > 0 && slices.Contains(d.Secrets, SecretName{Store: store, Key: key}) {
		return nil
	}
	if len(d.Secrets) == 0 && !first {
		return nil
	}
	return NewError("step_up_required", "The delegation does not name this secret. A person decides it, with a passkey.")
}
