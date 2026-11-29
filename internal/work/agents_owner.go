package work

import (
	"context"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// DisableAgentsOf switches off every agent a person owns (the person accountable for it; its token is the one they saw)
// and returns the names of those that were on. An agent is switched on again only by an administrator, by name.
func (s *Store) DisableAgentsOf(ctx context.Context, owner string) ([]string, error) {
	var names []string
	err := s.tx(ctx, func(tx DB) error {
		var err error
		names, err = store.DisableAgentsOwnedBy(ctx, tx, owner)
		return err
	})
	return names, err
}
