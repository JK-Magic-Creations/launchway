package entry

import (
	"context"
	"errors"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// InTransaction refuses a call that has no transaction, or whose transaction is not the scope's Organization's. Both Recorders
// call it first.
func InTransaction(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	if tx == nil {
		return ErrNotInTx
	}
	if err := tenancy.BoundTo(ctx, tx, scope); err != nil {
		if errors.Is(err, tenancy.ErrWrongOrganization) || errors.Is(err, tenancy.ErrNoScope) {
			return ErrWrongOrganization
		}
		return err
	}
	return nil
}
