package engine

import (
	"context"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// atNow gives a change to a built-in account the server's clock, ahead of the caller's own options.
func (e *Engine) atNow(opts []store.ChangeOpt) []store.ChangeOpt {
	return append([]store.ChangeOpt{store.At(e.now().UnixMilli())}, opts...)
}

// reportRefusedCredentials runs at every start and only reads: for each Organization it logs how many credentials are
// refused because they were made under a built-in account's name and nothing shows the account made them (the upgrade
// sorts them once; see schemaCredentialSource), and every name that a built-in account and a person of the identity
// provider both hold. It changes nothing; an administrator deletes the refused credentials (People).
func (e *Engine) reportRefusedCredentials() error {
	if !e.knows(schemaCredentialSource) {
		return nil
	}
	return e.wall.registry.ForEachBase(context.Background(), func(sc store.Scope) error {
		refused, err := e.wall.identity.RefusedCredentials(sc, "")
		if err != nil {
			return err
		}
		if len(refused) > 0 {
			names := map[string]bool{}
			for _, r := range refused {
				names[r.User] = true
			}
			e.log.Warn("some credentials are refused: they were made before the upgrade under the name of a built-in account, and nothing shows the account made them; delete them in People, or have the person sign in again and make new ones",
				"organization", string(sc.ID()), "credentials", len(refused), "people", len(names))
		}
		clashes, err := e.wall.identity.NameClashes(sc)
		if err != nil {
			return err
		}
		for _, c := range clashes {
			e.log.Warn("a name is both a built-in account and a person of the identity provider: the provider's person is refused until one of them has another name",
				"name", c.Name, "organization", string(sc.ID()))
		}
		return nil
	})
}
