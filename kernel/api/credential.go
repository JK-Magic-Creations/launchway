package api

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// The kinds of credential a route accepts (x-launchway-credential): an operator's, a person's or a Station's.
const (
	CredentialOperator = contract.CredentialOperator
	CredentialPerson   = contract.CredentialPerson
	CredentialStation  = contract.CredentialStation
	CredentialRole     = contract.CredentialRole
)

type credentialKey struct{}

// withCredential gives the Authenticator the one kind of credential the route accepts.
func withCredential(ctx context.Context, kind string) context.Context {
	return context.WithValue(ctx, credentialKey{}, kind)
}

type operationKey struct{}

// withOperation gives the Authenticator the id of the operation the request is for.
func withOperation(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, operationKey{}, id)
}

// OperationID is the id of the operation the request being authenticated is for, as the contract declares it, or "" when the server
// did not say. An Authenticator may hold one operation to more than the others (the identity part keeps the replay memory of the
// claim of a Station in the database); it never lets a request through by it.
func OperationID(ctx context.Context) string {
	if id, ok := ctx.Value(operationKey{}).(string); ok {
		return id
	}
	return ""
}

// Credential is the one kind of credential the route being served accepts, as the contract declares it: CredentialOperator,
// CredentialPerson or CredentialStation, or "" when the server did not say. An Authenticator reads only that kind and refuses the
// request when it is "".
func Credential(ctx context.Context) string {
	if kind, ok := ctx.Value(credentialKey{}).(string); ok {
		return kind
	}
	return ""
}

type bearerKey struct{}

// withBearer tells the Authenticator whether the route accepts a bearer token (x-launchway-bearer).
func withBearer(ctx context.Context, accepts bool) context.Context {
	return context.WithValue(ctx, bearerKey{}, accepts)
}

// Bearer says the route being served accepts a bearer token of the kind of credential it accepts, as the contract declares
// (x-launchway-bearer). An Authenticator reads an Authorization header only when it is true, and refuses the request when it is
// not: a route that does not say it accepts a bearer token accepts none.
func Bearer(ctx context.Context) bool {
	if accepts, ok := ctx.Value(bearerKey{}).(bool); ok {
		return accepts
	}
	return false
}

type delegationBearerKey struct{}

// withDelegationBearer tells the Authenticator that the route takes no bearer token of its own, but may be called by one that holds a
// delegation (x-launchway-delegation).
func withDelegationBearer(ctx context.Context, may bool) context.Context {
	return context.WithValue(ctx, delegationBearerKey{}, may)
}

// DelegationBearer says the route being served may be called by a token that holds a delegation, though Bearer is false. An
// Authenticator that reads the token then marks the Principal NeedsDelegation, and the door serves it nothing without one.
func DelegationBearer(ctx context.Context) bool {
	may, ok := ctx.Value(delegationBearerKey{}).(bool)
	return ok && may
}

type addressKey struct{}

// withAddress tells the Authenticator the network address the request is counted against (see addressOfPeer).
func withAddress(ctx context.Context, address string) context.Context {
	return context.WithValue(ctx, addressKey{}, address)
}

// RequestAddress is the network address the request being authenticated is counted against, or "" when the server did not say (the
// check of a credential again for a stream that is already open, which is no new use of it). An Authenticator uses it to note where a
// credential was used from; it never lets a request through by it.
func RequestAddress(ctx context.Context) string {
	if address, ok := ctx.Value(addressKey{}).(string); ok {
		return address
	}
	return ""
}
