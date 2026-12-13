package api

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
)

// The kinds of credential a route accepts (x-launchway-credential): an operator's or a person's.
const (
	CredentialOperator = contract.CredentialOperator
	CredentialPerson   = contract.CredentialPerson
)

type credentialKey struct{}

// withCredential gives the Authenticator the one kind of credential the route accepts.
func withCredential(ctx context.Context, kind string) context.Context {
	return context.WithValue(ctx, credentialKey{}, kind)
}

// Credential is the one kind of credential the route being served accepts, as the contract declares it: CredentialOperator or
// CredentialPerson, or "" when the server did not say. An Authenticator reads only that kind and refuses the request when it is "".
func Credential(ctx context.Context) string {
	if kind, ok := ctx.Value(credentialKey{}).(string); ok {
		return kind
	}
	return ""
}
