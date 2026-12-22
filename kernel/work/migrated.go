package work

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Migrated says whether the ledger of migrations holds the migration of the source with the name (without its number), read in the unit's own
// transaction. A module asks it about its own migrations through its kit (module.Kit.Migrated).
func Migrated(ctx context.Context, u *Unit, source, name string) (bool, error) {
	return tenancy.Migrated(ctx, u.Tx(), source, name)
}
