package tenancy

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// BoundTo says whether the transaction fn was given is bound to the Organization of the scope. A call that names an Organization
// in a query finds nothing of another one and says so as if there were nothing; a part that takes a scope along with the
// transaction asks this first and refuses a scope that is not the transaction's (ErrWrongOrganization), so the mistake is
// seen, not silent. A zero scope is ErrNoScope.
func BoundTo(ctx context.Context, tx Tx, scope Scope) error {
	if scope.IsZero() {
		return ErrNoScope
	}
	bound, err := data.BoundOrganization(ctx, tx)
	if err != nil {
		return err
	}
	if bound != scope.Organization().ID().String() {
		return ErrWrongOrganization
	}
	return nil
}

// Gate is what a guarded handle asks before each statement (see data.Gate).
type Gate = data.Gate

// Guarded returns a handle on tx that sends a statement only when gate lets it in, and otherwise returns the gate's error in
// place of running it. The kernel hands a module a guarded handle, so a handle kept beyond the work it was given for is refused
// at its next statement instead of reaching a transaction that belongs to other work or to none.
func Guarded(tx Tx, gate Gate) Tx { return data.Guard(tx, gate) }

// AppendOnlyTables names, with their schema, the tables that only ever grow (the data layer's pinned list): the parts that check
// them read the names from here, since only the tenancy part reaches the data layer.
func AppendOnlyTables() []string {
	var out []string
	for _, t := range data.AppendOnly() {
		out = append(out, t.Name)
	}
	return out
}

// Migrated says whether the ledger of migrations holds the migration of the source with the name (without its number), read in tx.
func Migrated(ctx context.Context, tx Tx, source, name string) (bool, error) {
	return data.MigratedIn(ctx, tx, source, name)
}
