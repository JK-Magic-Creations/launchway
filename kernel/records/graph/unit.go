package graph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// ErrNotReadable means a read names a kind of node or of edge that its module may not read: one that neither the module nor a
// module it needs declared.
const ErrNotReadable Err = "graph: kind outside the module and its needs"

// Units is the graph as one module uses it: the forms that write and read in the transaction of the module's unit of work, as the
// module, and nothing else. A module is handed Units (Kit.Graph), never the Graph, whose forms take a Scope and are the kernel's.
// It writes only the kinds the module declared, and reads those and the kinds of the modules the module needs.
type Units struct {
	g      *Graph
	module string
	// owners are the owners whose kinds the module reads: itself and the modules it needs.
	owners []string
}

// UnitsFor is the graph as the named module uses it: it writes the kinds the module declared and reads those and the kinds of the
// modules it needs. A nil Graph gives a Units that refuses every write and read (ErrNotReady).
func (g *Graph) UnitsFor(module string, needs []string) *Units {
	return &Units{g: g, module: module, owners: append([]string{module}, needs...)}
}

// begin checks the unit is this module's, alive, and returns the graph.
func (u *Units) begin(unit *work.Unit) (*Graph, error) {
	if u == nil || u.g == nil {
		return nil, ErrNotReady
	}
	if err := unit.Err(); err != nil {
		return nil, err
	}
	if unit.Module() != u.module {
		return nil, fmt.Errorf("%w: the unit is module %q's, not %q's", ErrNotYourKind, unit.Module(), u.module)
	}
	return u.g, nil
}

// WriteIn records a batch in the unit's transaction, as the unit's module: the module writes only the kinds it declared, and
// each span carries the unit's call. A batch is at most the setting MaxBatch items, a key at most MaxKeyBytes, the properties of
// a node or an edge at most MaxPropsBytes as JSON and only those the kind declares. An edge that stops holding is ended
// (Batch.Ends, or Batch.Removes of a node), never deleted: its span stays, with the time it ended. The unit must record an entry of
// its own: the graph's rows are not bookkeeping, so a unit that wrote them and recorded nothing does not commit. A read-only unit
// writes nothing (ErrReadOnly); an ended one, ErrUnitEnded.
func (u *Units) WriteIn(ctx context.Context, unit *work.Unit, b Batch) (Result, error) {
	g, err := u.begin(unit)
	if err != nil {
		return Result{}, err
	}
	if unit.ReadOnly() {
		return Result{}, ErrReadOnly
	}
	return g.write(ctx, unit.Tx(), unit.Organization(), unit.Module(), unit.Call(), b)
}

// mayNode checks a kind of node is declared and one the module reads.
func (u *Units) mayNode(kind string) error {
	d, ok := u.g.reg.node(kind)
	switch {
	case !ok:
		return fmt.Errorf("%w: kind of node %q", ErrUndeclared, kind)
	case !slices.Contains(u.owners, d.owner):
		return fmt.Errorf("%w: %s is %s's, which module %s does not need", ErrNotReadable, kind, d.owner, u.module)
	}
	return nil
}

// mayEdge checks a kind of edge is declared and one the module reads.
func (u *Units) mayEdge(kind string) error {
	d, ok := u.g.reg.edge(kind)
	switch {
	case !ok:
		return fmt.Errorf("%w: kind of edge %q", ErrUndeclared, kind)
	case !slices.Contains(u.owners, d.owner):
		return fmt.Errorf("%w: %s is %s's, which module %s does not need", ErrNotReadable, kind, d.owner, u.module)
	}
	return nil
}

// readable says whether a kind of node is one the module reads.
func (u *Units) readable(kind string) bool {
	d, ok := u.g.reg.node(kind)
	return ok && slices.Contains(u.owners, d.owner)
}

// open starts a read in the unit's transaction: the planner is held to indexes for the read, inside a savepoint that done rolls
// back whatever the read returned, so the module's own statements that follow are neither held nor given the hold's statement
// timeout, and a statement of the read that fails or times out does not abort the unit's transaction. timeout bounds each
// statement of the read (zero is the hold's). The Organization is the unit's: its transaction is bound to it and the wall shows it
// that Organization's rows only. The unit's operation has already asked who may do the work; the kinds are the module's and its
// needs'.
func (*Units) open(ctx context.Context, unit *work.Unit, timeout time.Duration) (q *recordsdb.Queries, settled time.Time, done func(context.Context, error) error, err error) {
	settled, release, err := tenancy.HoldToIndexesBriefly(ctx, unit.Tx(), timeout)
	if err != nil {
		return nil, time.Time{}, nil, err
	}
	done = func(ctx context.Context, err error) error {
		if rerr := release(ctx); rerr != nil {
			return errors.Join(err, rerr)
		}
		return err
	}
	return recordsdb.New(unit.Tx()), settled, done, nil
}

// NodeIn returns the span of a node that holds now (at nil) or held at a time, in the unit's transaction. The kind must be one the
// module or a module it needs declared (ErrNotReadable). Cost: one probe of the key of the nodes.
func (u *Units) NodeIn(ctx context.Context, unit *work.Unit, ref Ref, at *time.Time) (n NodeSpan, err error) {
	g, err := u.begin(unit)
	if err != nil {
		return NodeSpan{}, err
	}
	if err = u.mayNode(ref.Kind); err != nil {
		return NodeSpan{}, err
	}
	q, _, done, err := u.open(ctx, unit, 0)
	if err != nil {
		return NodeSpan{}, err
	}
	defer func() { err = done(ctx, err) }()
	return g.node(ctx, q, unit.Organization(), ref, at)
}

// NeighborsIn returns a page of the edges of one kind out of or into a node, with the node at the other end, in the unit's
// transaction (see Graph.Neighbors for the order and the cost). The kinds of node and of edge must be ones the module reads
// (ErrNotReadable); an edge whose other end is a kind the module does not read is left out of the page, as if it were not there. A
// page is at most the setting MaxPage items, which bounds the fan-out of one call.
func (u *Units) NeighborsIn(ctx context.Context, unit *work.Unit, nq NeighborQuery) (p NeighborPage, err error) {
	g, err := u.begin(unit)
	if err != nil {
		return NeighborPage{}, err
	}
	if err = g.checkNeighbor(nq); err != nil {
		return NeighborPage{}, err
	}
	if err = u.mayNode(nq.Of.Kind); err != nil {
		return NeighborPage{}, err
	}
	if err = u.mayEdge(nq.Kind); err != nil {
		return NeighborPage{}, err
	}
	q, settled, done, err := u.open(ctx, unit, 0)
	if err != nil {
		return NeighborPage{}, err
	}
	defer func() { err = done(ctx, err) }()
	page, err := g.neighbors(ctx, q, unit.Organization(), settled, nq)
	if err != nil {
		return NeighborPage{}, err
	}
	page.Items = slices.DeleteFunc(page.Items, func(n Neighbor) bool { return !u.readable(n.Node.Kind) })
	return page, nil
}

// WalkIn follows the edges of the kinds given from a node, in the unit's transaction (see Graph.Walk for the order, the budget and
// the cost). The start, and every kind of edge, must be ones the module reads (ErrNotReadable); a node of a kind the module does not
// read is not reached and the walk does not go through it. The budget is bounded by the settings: at most MaxWalkDepth steps,
// MaxWalkRows edges and MaxWalkTime, whatever the query asks, and the walk says why it stopped (Cut).
func (u *Units) WalkIn(ctx context.Context, unit *work.Unit, wq WalkQuery) (w Walk, err error) {
	g, err := u.begin(unit)
	if err != nil {
		return Walk{}, err
	}
	if err = g.checkWalk(wq); err != nil {
		return Walk{}, err
	}
	if err = u.mayNode(wq.From.Kind); err != nil {
		return Walk{}, err
	}
	for _, k := range wq.Kinds {
		if err = u.mayEdge(k); err != nil {
			return Walk{}, err
		}
	}
	// The time of the walk is kept by the database, not by the context: a statement that runs past its share is ended inside the
	// read's savepoint, the walk says it was cut by time, and the unit's transaction lives on. The walk's statements are at most
	// Depth + 1, each given an equal share of the time.
	b := g.budget(wq.Budget)
	q, settled, done, err := u.open(ctx, unit, b.Time/time.Duration(b.Depth+1))
	if err != nil {
		return Walk{}, err
	}
	defer func() { err = done(ctx, err) }()
	return g.walk(ctx, q, unit.Organization(), settled, wq, u.readable, true)
}
