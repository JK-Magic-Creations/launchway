package api

import (
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/forge/sshkeys"
)

// A person's own tokens and keys are the ones made with the same source as the session, token or key they ask with: a
// built-in account and a person of the identity provider who somehow share a name never see or end each other's.

func ownTokens(list []engine.APIToken, id *identity) []engine.APIToken {
	out := make([]engine.APIToken, 0, len(list))
	for _, t := range list {
		if t.Source == id.source {
			out = append(out, t)
		}
	}
	return out
}

func ownKeys(list []sshkeys.Key, id *identity) []sshkeys.Key {
	out := make([]sshkeys.Key, 0, len(list))
	for _, k := range list {
		if k.Source == id.source {
			out = append(out, k)
		}
	}
	return out
}
