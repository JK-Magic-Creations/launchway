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
