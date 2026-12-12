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

// AppendOnlyTables names, with their schema, the tables that only ever grow (the data layer's pinned list): the parts that check
// them read the names from here, since only the tenancy part reaches the data layer.
func AppendOnlyTables() []string {
	var out []string
	for _, t := range data.AppendOnly() {
		out = append(out, t.Name)
	}
	return out
}
