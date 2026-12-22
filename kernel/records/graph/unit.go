package graph

import (
	"context"
	"encoding/json"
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
	// reads are the shared kinds of the kernel the module opted into (Manifest.GraphReads).
	reads []string
}

// UnitsFor is the graph as the named module uses it: it writes the kinds the module declared and reads those, the kinds of the
// modules it needs, and the shared kinds of the kernel it named in reads (only the properties they share). A nil Graph gives a
// Units that refuses every write and read (ErrNotReady).
func (g *Graph) UnitsFor(module string, needs, reads []string) *Units {
	return &Units{g: g, module: module, owners: append([]string{module}, needs...), reads: slices.Clone(reads)}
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
//
// A batch is written in the order of its nodes' ids, so two units that write the same things do not wait for each other in a
// circle. A unit that writes several batches orders only within each: another that takes the same things the other way round may be
// ended by the database as a deadlock, a conflict (tenancy.IsConflicting) that the caller is answered and runs the unit again
// after. So is a unit that began before another wrote the same thing and writes it after. A unit that changes or removes a node and says the scope about
// that node (SayIn) writes first: saying holds the node, and two units that said before they wrote would each wait for the other.
func (u *Units) WriteIn(ctx context.Context, unit *work.Unit, b Batch) (Result, error) {
	g, err := u.begin(unit)
	if err != nil {
		return Result{}, err
	}
	if unit.ReadOnly() {
		return Result{}, ErrReadOnly
	}
	if err = g.direct(b); err != nil {
		return Result{}, err
	}
	return g.write(ctx, unit.Tx(), unit.Organization(), unit.Module(), unit.Call(), b)
}

// shared says whether a kind is a shared kind of the kernel the module opted into.
func (u *Units) shared(kind string) bool {
	_, ok := u.g.reg.sharedKind(kind)
	return ok && slices.Contains(u.reads, kind)
}

// mayNode checks a kind of node is declared and one the module reads.
func (u *Units) mayNode(kind string) error {
	d, ok := u.g.reg.node(kind)
	switch {
	case !ok:
		return fmt.Errorf("%w: kind of node %q", ErrUndeclared, kind)
	case !slices.Contains(u.owners, d.owner) && !u.shared(kind):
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
	case !slices.Contains(u.owners, d.owner) && !u.shared(kind):
		return fmt.Errorf("%w: %s is %s's, which module %s does not need", ErrNotReadable, kind, d.owner, u.module)
	}
	return nil
}

// readableKinds are the kinds of node at the other end of an edge that the module may be shown.
func (u *Units) readableKinds() []string {
	out := u.g.reg.nodeKindsOf(u.owners)
	for _, k := range u.reads {
		if _, isNode := u.g.reg.node(k); isNode && u.shared(k) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// shown is the properties of a node or an edge of a kind as the module sees them: all of them for a kind it owns or needs, and only
// the shared ones for a shared kind of the kernel.
func (u *Units) shown(kind string, props json.RawMessage) json.RawMessage {
	d, isNode := u.g.reg.node(kind)
	owner := d.owner
	if !isNode {
		e, _ := u.g.reg.edge(kind)
		owner = e.owner
	}
	names, shared := u.g.reg.sharedKind(kind)
	if slices.Contains(u.owners, owner) || !shared {
		return props
	}
	var all map[string]json.RawMessage
	if json.Unmarshal(props, &all) != nil {
		return json.RawMessage("{}")
	}
	kept := make(map[string]json.RawMessage, len(names))
	for _, n := range names {
		if v, ok := all[n]; ok {
			kept[n] = v
		}
	}
	out, err := json.Marshal(kept)
	if err != nil {
		return json.RawMessage("{}")
	}
	return out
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
		// The release runs even when the caller's context has ended: a savepoint left open would keep the hold on the unit's
		// transaction, and the rollback that undoes it is the transaction's own business, not the caller's.
		rctx, stop := tenancy.Cleanup(ctx)
		defer stop()
		if rerr := release(rctx); rerr != nil {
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
	n, err = g.node(ctx, q, unit.Organization(), ref, at)
	n.Props = u.shown(ref.Kind, n.Props)
	return n, err
}

// NeighborsIn returns a page of the edges of one kind out of or into a node, with the node at the other end, in the unit's
// transaction (see Graph.Neighbors for the order and the cost). The kinds of node and of edge must be ones the module reads
// (ErrNotReadable); an edge whose other end is a kind the module does not read is left out before the page is taken (the statement
// filters on the kind of the other end), as if it were not there: a page is as full as the edges the module may see allow, and its
// size says nothing of the edges it may not. A page is at most the setting MaxPage items, which bounds the fan-out of one call.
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
	allowed := u.readableKinds()
	if len(allowed) == 0 {
		return NeighborPage{}, nil
	}
	q, settled, done, err := u.open(ctx, unit, 0)
	if err != nil {
		return NeighborPage{}, err
	}
	defer func() { err = done(ctx, err) }()
	page, err := g.neighbors(ctx, q, unit.Organization(), settled, nq, allowed)
	for i := range page.Items {
		page.Items[i].Edge.Props = u.shown(nq.Kind, page.Items[i].Edge.Props)
	}
	return page, err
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
	allowed := u.readableKinds() // never empty: the start is a kind the module reads
	// The time of the walk is kept by the database, not by the context: a statement that runs past its share is ended inside the
	// read's savepoint, the walk says it was cut by time, and the unit's transaction lives on. The walk's statements are at most
	// Depth + 1, each given an equal share of the time.
	b := g.budget(wq.Budget)
	q, settled, done, err := u.open(ctx, unit, b.Time/time.Duration(b.Depth+1))
	if err != nil {
		return Walk{}, err
	}
	defer func() { err = done(ctx, err) }()
	w, err = g.walk(ctx, q, unit.Organization(), settled, wq, allowed, true)
	for i := range w.Reached {
		w.Reached[i].Via.Props = u.shown(w.Reached[i].Via.Kind, w.Reached[i].Via.Props)
	}
	return w, err
}
