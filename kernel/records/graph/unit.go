package graph

import (
	"context"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Units is the graph as a module uses it: the form that writes in the transaction of the module's unit of work, as the module, and
// nothing else. A module is handed Units, never the Graph, whose forms take a Scope and are the kernel's.
type Units struct{ g *Graph }

// Units is the graph as a module uses it. A nil Graph gives a Units that refuses every write (ErrNotReady).
func (g *Graph) Units() *Units { return &Units{g: g} }

// WriteIn records a batch in the unit's transaction, as the unit's module: the module writes only the kinds it declared, and
// each span carries the unit's call. The unit must record an entry of its own: the graph's rows are not bookkeeping, so a unit that
// wrote them and recorded nothing does not commit. A read-only unit writes nothing (ErrReadOnly); an ended one, ErrUnitEnded.
func (u *Units) WriteIn(ctx context.Context, unit *work.Unit, b Batch) (Result, error) {
	if u == nil || u.g == nil {
		return Result{}, ErrNotReady
	}
	if err := unit.Err(); err != nil {
		return Result{}, err
	}
	if unit.ReadOnly() {
		return Result{}, ErrReadOnly
	}
	return u.g.write(ctx, unit.Tx(), unit.Organization(), unit.Module(), unit.Call(), b)
}
