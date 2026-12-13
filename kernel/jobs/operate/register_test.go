package operate

import (
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
)

// register and registerLong are the forms of the jobs server's own tests: their handlers see the transaction and the lease.
func (r *Registry) register(kind string, h txHandler, opts KindOptions) error {
	if h == nil {
		return fmt.Errorf("%w: a kind needs a handler", ErrInvalid)
	}
	opts, err := r.kindOptions(kind, opts, DefaultTxTimeout, MaxTxTimeout)
	if err != nil {
		return err
	}
	r.kinds[kind] = kindEntry{module: testModule, handler: h, opts: opts}
	return nil
}

func (r *Registry) registerLong(kind string, h longTx, opts KindOptions) error {
	if h == nil {
		return fmt.Errorf("%w: a kind needs a handler", ErrInvalid)
	}
	opts, err := r.kindOptions(kind, opts, DefaultLongTimeout, MaxLongTimeout)
	if err != nil {
		return err
	}
	r.kinds[kind] = kindEntry{module: testModule, long: h, opts: opts}
	return nil
}

// testModule owns the kinds the jobs server's own tests register: they change the example module's tables, so their units are
// the example module's.
const testModule = example.Name
