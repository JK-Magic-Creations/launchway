package api

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// TransportIdentity says who a connection is in one Organization, once the door has found the Organization the address names: the
// Principal the credential the connection proved stands for there, or the zero Principal when it stands for no one there (a person
// who is no member is the anonymous caller). It is how a transport that authenticates once, before any address is known, such as a
// Git connection over SSH, joins the decision every request of the door ends in.
type TransportIdentity func(ctx context.Context, organization uuid.UUID) (Principal, error)

// ErrTransportAddress is wrapped by the refusal of an address a name-based request names badly: an Organization that is not in its
// canonical form, a repository name the module does not serve, or an operation the door does not decide.
var ErrTransportAddress = errors.New("api: the transport address is not accepted")

// TransportResolver is the door's decision for a request that names its Organization and repository by name and brings its own
// credential check. The door of a Git transport is one, and a request that arrives by another way than HTTP is decided by it: the
// same address rules, the same Organization states, the same module decision, the same Authorizer and the same record of a push.
type TransportResolver interface {
	// ResolveNamed makes the call for one operation (TransportFetch or TransportReceive) on the repository organization/repository.
	// The call is lazy, as the one the door gives its backend is: its Resolve runs the decision, and may be run again for a fresh one.
	ResolveNamed(organization, repository, operation string, identity TransportIdentity) (TransportCall, error)
}

// ResolveNamed implements TransportResolver.
func (d *transportDoor) ResolveNamed(organization, repository, operation string, identity TransportIdentity) (TransportCall, error) {
	if identity == nil {
		return TransportCall{}, errors.New("api: a named transport request needs an identity")
	}
	if operation != TransportFetch && operation != TransportReceive {
		return TransportCall{}, fmt.Errorf("%w: operation %q", ErrTransportAddress, operation)
	}
	if err := admin.ValidateSlug(organization); err != nil {
		return TransportCall{}, fmt.Errorf("%w: the Organization is not in its canonical lowercase form", ErrTransportAddress)
	}
	if err := d.cfg.ValidateName(repository); err != nil {
		return TransportCall{}, fmt.Errorf("%w: the repository name is not in the form the module serves", ErrTransportAddress)
	}
	a := transportAddress{org: organization, name: repository, operation: operation}
	method := "GET"
	if operation == TransportReceive {
		method = "POST"
	}
	call := TransportCall{Operation: operation, Organization: uuid.NameSpaceOID, Repository: uuid.NameSpaceOID}
	call.Resolve = func(ctx context.Context) TransportCall {
		ctx, cancel := context.WithTimeout(ctx, d.cfg.DecideTimeout)
		defer cancel()
		fresh := call
		fresh.Resolve = nil
		fresh.StartBy = d.cfg.Clock.Now().Add(d.cfg.DecideTimeout)
		return d.resolveFor(ctx, Principal{}, identity, method, a, fresh)
	}
	return call, nil
}

type transportViaKey struct{}

// TransportVia is how a request of a transport reached the door when it was not the smart HTTP protocol, and the credential it proved:
// the name of the way ("ssh") and the SHA256 fingerprint of the key, which a push's record names beside the caller.
type TransportVia struct{ Way, Credential string }

// WithTransportVia returns a context that tells the module's record of a push how the caller came in. The record runs under the context
// the backend gives it, so the backend of a way in other than HTTP sets this before it calls TransportCall.Record.
func WithTransportVia(ctx context.Context, via TransportVia) context.Context {
	return context.WithValue(ctx, transportViaKey{}, via)
}

// TransportViaFrom is what WithTransportVia set, and false for a request that came in by the smart HTTP protocol.
func TransportViaFrom(ctx context.Context) (TransportVia, bool) {
	via, ok := ctx.Value(transportViaKey{}).(TransportVia)
	return via, ok
}
