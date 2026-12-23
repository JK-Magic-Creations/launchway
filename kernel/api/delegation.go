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
	// Kind is the kind of store of a vault entry (vault or kubernetes), whose stores of two kinds may share a name; empty for a secret
	// a grant or a pipeline's credential names, which is a store of a Station.
	Kind  string `json:"kind,omitempty"`
	Store string `json:"store"`
	Key   string `json:"key"`
}

// Delegation is the delegation of one request. The Authorizer makes it and keeps Secrets current.
type Delegation struct {
	ID uuid.UUID
	// Maker is the member who made it, whose rights it lends.
	Maker uuid.UUID
	// Secrets are the only secrets a decision made by it may name; one that names none decides about none.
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

// FreshPasskeyFor is FreshPasskey for a decision about the secret of a store and a key. A delegation stands in only for a secret it
// names.
func (c *Call) FreshPasskeyFor(within time.Duration, kind, store, key string) error {
	d := c.delegation
	if d == nil || !d.Bound {
		return FreshPasskey(c, within)
	}
	if slices.Contains(d.Secrets, SecretName{Kind: kind, Store: store, Key: key}) {
		return nil
	}
	return unnamedSecret()
}

// NamedByDelegation refuses a request that stands on a delegation alone and is about a secret the delegation does not name, on a route
// that asks a person for no passkey of its own.
func (c *Call) NamedByDelegation(store, key string) error {
	if d := c.delegation; d != nil && d.Relied && !slices.Contains(d.Secrets, SecretName{Store: store, Key: key}) {
		return unnamedSecret()
	}
	return nil
}

func unnamedSecret() error {
	return NewError("step_up_required", "The delegation does not name this secret. A person decides it, with a passkey.")
}
