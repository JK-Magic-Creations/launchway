package graph

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	// ErrDenied means the viewer may not read the graph of the Organization.
	ErrDenied Err = "graph: denied"
	// ErrNotFound means the node did not hold at the time asked.
	ErrNotFound Err = "graph: not found"
	// ErrBadCursor means a cursor that no read of the graph made.
	ErrBadCursor Err = "graph: bad cursor"
)

// PermissionRead is the permission a read of an Organization's graph needs.
const PermissionRead = "graph.read"

// Viewer says whether the caller may read the graph of an Organization (PermissionRead). Every read asks it first, through one
// function (Graph.allowed), which is where a check of each node's Project will be asked when Projects carry permissions.
type Viewer interface {
	MayReadGraph(ctx context.Context, scope tenancy.Scope) error
}

// Direction is the way a read follows edges: Out from their start to their end, In from their end to their start.
type Direction int

const (
	// Out follows an edge from its start to its end.
	Out Direction = iota
	// In follows an edge from its end to its start.
	In
)

// NodeSpan is a span of a node. Ended is nil while it holds.
type NodeSpan struct {
	Ref
	ID                                  uuid.UUID
	Props                               json.RawMessage
	How                                 How
	Writer, Operation, Request, EndedBy string
	Begun                               time.Time
	Ended                               *time.Time
}

// EdgeSpan is a span of an edge. Ended is nil while it holds.
type EdgeSpan struct {
	ID                                  uuid.UUID
	Kind                                string
	From, To                            uuid.UUID
	Props                               json.RawMessage
	How                                 How
	Writer, Operation, Request, EndedBy string
	Begun                               time.Time
	Ended                               *time.Time
}

// Neighbor is an edge and the node at its other end.
type Neighbor struct {
	Edge EdgeSpan
	Node Ref
	// NodeEnded says the edge holds but the node at its other end does not: its owner removed it and the edge is another owner's,
	// left behind. The edge is as stale as the node; a reader that follows it should treat the node as gone.
	NodeEnded bool
}

// NeighborQuery asks for the edges of one kind out of or into a node, now (At nil) or at a time, a page at a time.
type NeighborQuery struct {
	Of        Ref
	Kind      string
	Direction Direction
	At        *time.Time
	// After is the Next of the page before; empty for the first page. Limit is the most items (zero is the setting Page).
	After string
	Limit int
}

// NeighborPage is a page of neighbors. Next is empty on the last page. SettledBefore is the time before which the graph is
// final: a transaction begun before it has committed or never will, so a read at a time after it may still change.
type NeighborPage struct {
	Items         []Neighbor
	Next          string
	SettledBefore time.Time
}

// Budget bounds a walk: the most steps from its start, the most edges it reads, and the longest it runs. A zero field is the
// setting's default; a field past the setting's most is the most.
type Budget struct {
	Depth, Rows int
	Time        time.Duration
}

// Cut says why a walk stopped before it saw everything. CutNone means it saw every node it could reach.
type Cut string

const (
	// CutNone means the walk saw every node it could reach.
	CutNone Cut = ""
	// CutDepth means the walk stopped at its depth limit.
	CutDepth Cut = "depth"
	// CutRows means the walk stopped at its row limit.
	CutRows Cut = "rows"
	// CutTime means the walk stopped at its time limit.
	CutTime Cut = "time"
)

// WalkQuery asks for the nodes reached from a node by edges of the kinds given, in one direction, now or at a time.
type WalkQuery struct {
	From      Ref
	Kinds     []string
	Direction Direction
	At        *time.Time
	Budget    Budget
}

// Reached is a node a walk reached, how far from the start, and the edge it was first reached by.
type Reached struct {
	Node  Ref
	ID    uuid.UUID
	Depth int
	Via   EdgeSpan
	// NodeEnded says the node holds no span now though the edge that led to it does (see Neighbor.NodeEnded); the walk does not go on
	// through such a node.
	NodeEnded bool
}

// Walk is what a walk reached, in the order reached (breadth first), and whether it was cut.
type Walk struct {
	Reached       []Reached
	Cut           Cut
	SettledBefore time.Time
}

// ChangeQuery asks what began or ended after From and by Until, a page at a time.
type ChangeQuery struct {
	From, Until time.Time
	After       string
	Limit       int
}

// Change is a span that began or ended at a time: a node's or an edge's.
type Change struct {
	At    time.Time
	Began bool
	Node  *NodeSpan
	Edge  *EdgeSpan
}

// ChangePage is a page of changes in the order of their time.
type ChangePage struct {
	Items         []Change
	Next          string
	SettledBefore time.Time
}

// farAhead stands for "now" in the statements that take a time: every span that holds now ends after it, and began before it.
func farAhead() time.Time { return time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC) }

// open checks the transaction and the permission, and holds the planner to walks of indexes for the rest of the transaction.
func (g *Graph) open(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer) (*recordsdb.Queries, time.Time, error) {
	if tx == nil {
		return nil, time.Time{}, ErrNoTransaction
	}
	if err := tenancy.BoundTo(ctx, tx, scope); err != nil {
		return nil, time.Time{}, err
	}
	if err := g.allowed(ctx, v, scope); err != nil {
		return nil, time.Time{}, err
	}
	settled, err := tenancy.HoldToIndexes(ctx, tx)
	return recordsdb.New(tx), settled, err
}

// allowed is the one place a read asks whether the viewer may read the graph.
func (*Graph) allowed(ctx context.Context, v Viewer, scope tenancy.Scope) error {
	if v == nil {
		return ErrDenied
	}
	if err := v.MayReadGraph(ctx, scope); err != nil {
		if errors.Is(err, ErrDenied) {
			return err
		}
		return fmt.Errorf("%w: %w", ErrDenied, err)
	}
	return nil
}

func (g *Graph) limit(n int) int {
	switch {
	case n <= 0:
		return g.set.Page
	case n > g.set.MaxPage:
		return g.set.MaxPage
	}
	return n
}

// Node returns the span of a node that holds now (at nil) or held at a time. Cost: one probe of the key of the nodes.
func (g *Graph) Node(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer, ref Ref, at *time.Time) (NodeSpan, error) {
	if _, err := g.own(ref.Kind, "", false); err != nil {
		return NodeSpan{}, err
	}
	q, _, err := g.open(ctx, tx, scope, v)
	if err != nil {
		return NodeSpan{}, err
	}
	return g.node(ctx, q, id0(scope), ref, at)
}

// NodesNow returns the properties of the nodes among refs that hold now, by their refs: a node that holds none is not in the answer.
// It is for a kernel part that is in the middle of a change of its own, on the transaction of the change: the hold on the planner is
// made inside a savepoint that is rolled back when the read is done, so the part's own statements that follow are not held, and an
// error of the read (a timeout, a refusal) does not end the transaction. At most MaxPage refs are asked for at once, and the cost is
// one probe of the key of the nodes for each, in one statement.
func (g *Graph) NodesNow(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer, refs []Ref) (out map[Ref]json.RawMessage, err error) {
	if tx == nil {
		return nil, ErrNoTransaction
	}
	if len(refs) > g.set.MaxPage {
		return nil, fmt.Errorf("%w: %d nodes asked for at once, at most %d", ErrTooLarge, len(refs), g.set.MaxPage)
	}
	if err = tenancy.BoundTo(ctx, tx, scope); err != nil {
		return nil, err
	}
	if err = g.allowed(ctx, v, scope); err != nil {
		return nil, err
	}
	out = make(map[Ref]json.RawMessage, len(refs))
	if len(refs) == 0 {
		return out, nil
	}
	org := id0(scope)
	byID := make(map[uuid.UUID]Ref, len(refs))
	ids := make([]uuid.UUID, 0, len(refs))
	for _, ref := range refs {
		if _, err = g.own(ref.Kind, "", false); err != nil {
			return nil, err
		}
		id := NodeID(org, ref.Kind, ref.Key)
		byID[id] = ref
		ids = append(ids, id)
	}
	_, release, err := tenancy.HoldToIndexesBriefly(ctx, tx, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		rctx, stop := tenancy.Cleanup(ctx)
		defer stop()
		err = errors.Join(err, release(rctx))
	}()
	rows, err := recordsdb.New(tx).GraphNodesHolding(ctx, recordsdb.GraphNodesHoldingParams{OrgID: org, NodeIds: ids})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out[byID[r.NodeID]] = json.RawMessage(r.Props)
	}
	return out, nil
}

// Holding is a node that holds now: its id, which orders a listing, and its key.
type Holding struct {
	ID  uuid.UUID
	Key string
}

// HoldingProjects lists the nodes of Projects (kind projects.project) that hold now, after an id (the zero id is from the start),
// in the order of ids, at most limit and at most the setting MaxPage. The Projects part uses it to find the nodes it should have
// ended.
func (g *Graph) HoldingProjects(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer, after uuid.UUID, limit int) (out []Holding, err error) {
	if tx == nil {
		return nil, ErrNoTransaction
	}
	most, err := int32Of(min(max(limit, 1), g.set.MaxPage))
	if err != nil {
		return nil, err
	}
	if err = tenancy.BoundTo(ctx, tx, scope); err != nil {
		return nil, err
	}
	if err = g.allowed(ctx, v, scope); err != nil {
		return nil, err
	}
	if _, err = g.own("projects.project", "", false); err != nil {
		return nil, err
	}
	_, release, err := tenancy.HoldToIndexesBriefly(ctx, tx, 0)
	if err != nil {
		return nil, err
	}
	defer func() {
		rctx, stop := tenancy.Cleanup(ctx)
		defer stop()
		err = errors.Join(err, release(rctx))
	}()
	rows, err := recordsdb.New(tx).GraphProjectsHolding(ctx, recordsdb.GraphProjectsHoldingParams{OrgID: id0(scope), AfterID: after, PageSize: most})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		out = append(out, Holding{ID: r.NodeID, Key: r.Key})
	}
	return out, nil
}

// node is Node on a reader that is open: the Organization's id and the statements of its transaction.
func (*Graph) node(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, ref Ref, at *time.Time) (NodeSpan, error) {
	id := NodeID(org, ref.Kind, ref.Key)
	var rows []recordsdb.GraphNodeHoldingRow
	var err error
	if at == nil {
		rows, err = q.GraphNodeHolding(ctx, recordsdb.GraphNodeHoldingParams{OrgID: org, NodeID: id})
	} else {
		var got []recordsdb.GraphNodeAtRow
		got, err = q.GraphNodeAt(ctx, recordsdb.GraphNodeAtParams{OrgID: org, NodeID: id, At: *at})
		for _, r := range got {
			if !r.BegunAt.After(*at) {
				rows = append(rows, recordsdb.GraphNodeHoldingRow(r))
			}
		}
	}
	if err != nil {
		return NodeSpan{}, err
	}
	if len(rows) == 0 || rows[0].KindName != ref.Kind || rows[0].Key != ref.Key {
		return NodeSpan{}, fmt.Errorf("%w: %s %q", ErrNotFound, ref.Kind, ref.Key)
	}
	r := rows[0]
	return NodeSpan{Ref: ref, ID: r.NodeID, Props: json.RawMessage(r.Props), How: How(r.How), Writer: r.Writer, Operation: r.Operation, Request: r.Request,
		EndedBy: deref(r.EndedRequest), Begun: r.BegunAt, Ended: ended(r.EndsAt)}, nil
}

func id0(scope tenancy.Scope) uuid.UUID { return scope.Organization().ID() }

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ended is the end of a span as the reads return it: the last day of the year 9999 stands for a span that holds.
func ended(t time.Time) *time.Time {
	if !t.Before(farAhead()) {
		return nil
	}
	return &t
}

// edgeRow is the shape every read of edges with their other end returns.
type edgeRow = recordsdb.GraphFrontierOutRow

func neighbor(r edgeRow) Neighbor {
	return Neighbor{Edge: EdgeSpan{ID: r.ID, Kind: r.KindName, From: r.FromID, To: r.ToID, Props: json.RawMessage(r.Props), How: How(r.How), Writer: r.Writer,
		Operation: r.Operation, Request: r.Request, EndedBy: deref(r.EndedRequest), Begun: r.BegunAt, Ended: ended(r.EndsAt)}, Node: Ref{Kind: r.EndKind, Key: r.EndKey},
		NodeEnded: r.EndGone && ended(r.EndsAt) == nil}
}

// The cursors of the reads are opaque text: base64 of the phase and the position after which the next page starts.
func encodeCursor(parts ...string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strings.Join(parts, "|")))
}

func decodeCursor(c string, n int) ([]string, error) {
	b, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return nil, ErrBadCursor
	}
	parts := strings.Split(string(b), "|")
	if len(parts) != n {
		return nil, ErrBadCursor
	}
	return parts, nil
}

func micros(t time.Time) string { return strconv.FormatInt(t.UnixMicro(), 10) }

func parseMicros(s string) (time.Time, error) {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return time.Time{}, ErrBadCursor
	}
	return time.UnixMicro(n).UTC(), nil
}

// checkNeighbor says whether the node and the kind of edge that a neighbor query names are declared.
func (g *Graph) checkNeighbor(nq NeighborQuery) error {
	if _, err := g.own(nq.Of.Kind, "", false); err != nil {
		return err
	}
	if _, ok := g.reg.edge(nq.Kind); !ok {
		return fmt.Errorf("%w: kind of edge %q", ErrUndeclared, nq.Kind)
	}
	return nil
}

// addHeld appends to the page the neighbors of the first n edges of rows that held, by the held test.
func addHeld(page *NeighborPage, rows []edgeRow, n int, held func(edgeRow) bool) {
	for _, r := range rows[:min(len(rows), n)] {
		if held(r) {
			page.Items = append(page.Items, neighbor(r))
		}
	}
}

// Neighbors returns a page of the edges of one kind out of (Out) or into (In) a node, with the node at the other end. Now, the
// edges that hold, in the order of the other end's id. At a time, first those that held then and still hold, then those that held
// then and have ended since, in the order of their end. Cost: at most two walks of an index of the edges from the cursor that
// together read at most Limit+1 rows, and one probe of the nodes per row. A page at a time leaves out the edges read that began
// after the time, so it may hold fewer than Limit items with a Next: its cost is bounded, not its length.
func (g *Graph) Neighbors(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer, nq NeighborQuery) (NeighborPage, error) {
	if err := g.checkNeighbor(nq); err != nil {
		return NeighborPage{}, err
	}
	q, settled, err := g.open(ctx, tx, scope, v)
	if err != nil {
		return NeighborPage{}, err
	}
	return g.neighbors(ctx, q, id0(scope), settled, nq, nil)
}

// neighbors is Neighbors on a reader that is open. allowed, when it is not empty, is the kinds of node at the other end the read may
// return: the statement leaves out the others before it takes its page, so the size of a page does not say how many were left out.
func (g *Graph) neighbors(ctx context.Context, q *recordsdb.Queries, orgID uuid.UUID, settled time.Time, nq NeighborQuery, allowed []string) (NeighborPage, error) {
	phase, afterAt, afterID, err := neighborCursor(nq.After)
	if err != nil {
		return NeighborPage{}, err
	}
	org, node, limit := orgID, NodeID(orgID, nq.Of.Kind, nq.Of.Key), g.limit(nq.Limit)
	page := NeighborPage{SettledBefore: settled}
	// held says whether an edge a statement read held at the time of the read; a read now keeps every edge, since every one read
	// holds now. A page reads at most Limit rows and returns those that held: a page of a read at a time may be short, and Next
	// says whether more may follow, so the cost of a page is bounded by its Limit whatever the history of the node.
	held := func(r edgeRow) bool { return nq.At == nil || !r.BegunAt.After(*nq.At) }
	examined := 0
	if phase == "h" {
		rows, herr := g.holding(ctx, q, edgeAt{nq.Direction, org, node, nq.Kind, allowed}, afterID, limit+1)
		if herr != nil {
			return NeighborPage{}, herr
		}
		addHeld(&page, rows, limit, held)
		if len(rows) > limit {
			page.Next = encodeCursor("h", "", g.end(rows[limit-1], nq.Direction).String())
			return page, nil
		}
		if nq.At == nil {
			return page, nil
		}
		examined, afterAt, afterID = len(rows), *nq.At, uuid.Nil
	}
	room := limit - examined
	if nq.At == nil {
		return NeighborPage{}, ErrBadCursor
	}
	if room == 0 {
		page.Next = encodeCursor("e", micros(*nq.At), uuid.Nil.String())
		return page, nil
	}
	rows, err := g.endedAfter(ctx, q, edgeAt{nq.Direction, org, node, nq.Kind, allowed}, *nq.At, afterAt, afterID, room+1)
	if err != nil {
		return NeighborPage{}, err
	}
	addHeld(&page, rows, room, held)
	if len(rows) > room {
		last := rows[room-1]
		page.Next = encodeCursor("e", micros(last.EndsAt), g.end(last, nq.Direction).String())
	}
	return page, nil
}

// neighborCursor reads the cursor of a page of neighbors: the phase ("h" for the edges that hold, "e" for those ended since the
// time of the read) and the position after which the page starts.
func neighborCursor(c string) (phase string, afterAt time.Time, afterID uuid.UUID, err error) {
	if c == "" {
		return "h", time.Time{}, uuid.Nil, nil
	}
	parts, err := decodeCursor(c, 3)
	if err != nil {
		return "", time.Time{}, uuid.Nil, err
	}
	if afterID, err = uuid.Parse(parts[2]); err != nil || (parts[0] != "h" && parts[0] != "e") {
		return "", time.Time{}, uuid.Nil, ErrBadCursor
	}
	if parts[0] == "e" {
		if afterAt, err = parseMicros(parts[1]); err != nil {
			return "", time.Time{}, uuid.Nil, err
		}
	}
	return parts[0], afterAt, afterID, nil
}

// edgeAt is the node and kind of edge a page of neighbors reads, the way, and the kinds of node at the other end it may return.
type edgeAt struct {
	dir     Direction
	org     uuid.UUID
	node    uuid.UUID
	kind    string
	allowed []string
}

func (g *Graph) holding(ctx context.Context, q *recordsdb.Queries, e edgeAt, after uuid.UUID, n int) ([]edgeRow, error) {
	size, serr := int32Of(n)
	if serr != nil {
		return nil, serr
	}
	if len(e.allowed) > 0 {
		return g.holdingAmong(ctx, q, e, after, size)
	}
	if e.dir == In {
		rows, err := q.GraphInHolding(ctx, recordsdb.GraphInHoldingParams{OrgID: e.org, NodeID: e.node, Kind: e.kind, AfterID: after, PageSize: size})
		return convert(rows, func(r recordsdb.GraphInHoldingRow) edgeRow { return edgeRow(r) }), err
	}
	rows, err := q.GraphOutHolding(ctx, recordsdb.GraphOutHoldingParams{OrgID: e.org, NodeID: e.node, Kind: e.kind, AfterID: after, PageSize: size})
	return convert(rows, func(r recordsdb.GraphOutHoldingRow) edgeRow { return edgeRow(r) }), err
}

func (g *Graph) endedAfter(ctx context.Context, q *recordsdb.Queries, e edgeAt, at, afterAt time.Time, after uuid.UUID, n int) ([]edgeRow, error) {
	size, serr := int32Of(n)
	if serr != nil {
		return nil, serr
	}
	if len(e.allowed) > 0 {
		return g.endedAfterAmong(ctx, q, e, at, afterAt, after, size)
	}
	if e.dir == In {
		rows, err := q.GraphInEndedAfter(ctx, recordsdb.GraphInEndedAfterParams{OrgID: e.org, NodeID: e.node, Kind: e.kind, At: at, AfterAt: afterAt, AfterID: after, PageSize: size})
		return convert(rows, func(r recordsdb.GraphInEndedAfterRow) edgeRow { return edgeRow(r) }), err
	}
	rows, err := q.GraphOutEndedAfter(ctx, recordsdb.GraphOutEndedAfterParams{OrgID: e.org, NodeID: e.node, Kind: e.kind, At: at, AfterAt: afterAt, AfterID: after, PageSize: size})
	return convert(rows, func(r recordsdb.GraphOutEndedAfterRow) edgeRow { return edgeRow(r) }), err
}

func (g *Graph) holdingAmong(ctx context.Context, q *recordsdb.Queries, e edgeAt, after uuid.UUID, size int32) ([]edgeRow, error) {
	far := g.farIDs(e.dir, []string{e.kind}, e.allowed)
	if e.dir == In {
		rows, err := q.GraphInHoldingAmong(ctx, recordsdb.GraphInHoldingAmongParams{OrgID: e.org, NodeID: e.node, FarIds: far, Kind: e.kind, AfterID: after, Allowed: e.allowed, PageSize: size})
		return convert(rows, func(r recordsdb.GraphInHoldingAmongRow) edgeRow { return edgeRow(r) }), err
	}
	rows, err := q.GraphOutHoldingAmong(ctx, recordsdb.GraphOutHoldingAmongParams{OrgID: e.org, NodeID: e.node, FarIds: far, Kind: e.kind, AfterID: after, Allowed: e.allowed, PageSize: size})
	return convert(rows, func(r recordsdb.GraphOutHoldingAmongRow) edgeRow { return edgeRow(r) }), err
}

func (g *Graph) endedAfterAmong(ctx context.Context, q *recordsdb.Queries, e edgeAt, at, afterAt time.Time, after uuid.UUID, size int32) ([]edgeRow, error) {
	far := g.farIDs(e.dir, []string{e.kind}, e.allowed)
	if e.dir == In {
		rows, err := q.GraphInEndedAfterAmong(ctx, recordsdb.GraphInEndedAfterAmongParams{OrgID: e.org, NodeID: e.node, FarIds: far, Kind: e.kind, At: at, AfterAt: afterAt, AfterID: after, Allowed: e.allowed, PageSize: size})
		return convert(rows, func(r recordsdb.GraphInEndedAfterAmongRow) edgeRow { return edgeRow(r) }), err
	}
	rows, err := q.GraphOutEndedAfterAmong(ctx, recordsdb.GraphOutEndedAfterAmongParams{OrgID: e.org, NodeID: e.node, FarIds: far, Kind: e.kind, At: at, AfterAt: afterAt, AfterID: after, Allowed: e.allowed, PageSize: size})
	return convert(rows, func(r recordsdb.GraphOutEndedAfterAmongRow) edgeRow { return edgeRow(r) }), err
}

func convert[T any](rows []T, f func(T) edgeRow) []edgeRow {
	out := make([]edgeRow, len(rows))
	for i, r := range rows {
		out[i] = f(r)
	}
	return out
}

// beyondProbe is how many edges out of the last level a walk reads to tell whether it was cut by its depth: an edge to a node not
// yet reached says it was; when every edge read leads back and as many were read as asked, the walk says it may have been.
const beyondProbe = 64

func (g *Graph) budget(b Budget) Budget {
	pick := func(v, def, most int) int {
		if v <= 0 {
			return def
		}
		return min(v, most)
	}
	b.Depth, b.Rows = pick(b.Depth, g.set.WalkDepth, g.set.MaxWalkDepth), pick(b.Rows, g.set.WalkRows, g.set.MaxWalkRows)
	switch {
	case b.Time <= 0:
		b.Time = g.set.WalkTime
	case b.Time > g.set.MaxWalkTime:
		b.Time = g.set.MaxWalkTime
	}
	return b
}

// Walk follows the edges of the kinds given from a node, breadth first, level by level, now or at a time, within its budget: each
// level is one statement over the level's nodes, which reads at most the edges left in the budget of rows plus one. It never
// recurses in the database and never loops (a node is reached once). It reports why it stopped (Cut) instead of returning a
// shorter answer as if it were whole. Cost: at most Depth statements and one more to tell a cut by depth; at most Rows edges read;
// each edge one probe of the index of the edges and one of the nodes.
func (g *Graph) Walk(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer, wq WalkQuery) (Walk, error) {
	if err := g.checkWalk(wq); err != nil {
		return Walk{}, err
	}
	q, settled, err := g.open(ctx, tx, scope, v)
	if err != nil {
		return Walk{}, err
	}
	return g.walk(ctx, q, id0(scope), settled, wq, nil, false)
}

// walk is Walk on a reader that is open. A node of a kind that is not among allowed is not reached, and the walk does not go on
// through it: the statement leaves such an edge out before it counts the rows, so it takes none of the walk's budget; no kinds
// allowed refuses nothing. A held walk (in a unit) takes its time from the statement timeout the caller set, and not from the
// context, whose end would abort the unit's transaction.
func (g *Graph) walk(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, settled time.Time, wq WalkQuery, allowed []string, held bool) (Walk, error) {
	var err error
	b := g.budget(wq.Budget)
	wctx := ctx
	if !held {
		var cancel context.CancelFunc
		wctx, cancel = context.WithTimeout(ctx, b.Time)
		defer cancel()
	}
	w := &walker{g: g, q: q, ctx: ctx, wctx: wctx, held: held, org: org, allowed: allowed, wq: wq, at: farAhead(), seen: map[uuid.UUID]bool{}}
	if wq.At != nil {
		w.at = *wq.At
	}
	start := NodeID(w.org, wq.From.Kind, wq.From.Key)
	w.seen[start] = true
	out := Walk{SettledBefore: settled}
	frontier, read := []uuid.UUID{start}, 0
	for depth := 1; depth <= b.Depth && len(frontier) > 0; depth++ {
		room := b.Rows - read
		if room <= 0 {
			out.Cut, err = w.beyond(frontier, CutRows)
			return out, err
		}
		rows, serr := w.step(frontier, room+1)
		if w.timedOut(serr) {
			out.Cut = CutTime
			return out, nil
		} else if serr != nil {
			return Walk{}, serr
		}
		if len(rows) > room {
			rows, out.Cut = rows[:room], CutRows
		}
		read += len(rows)
		var reached []Reached
		frontier, reached = w.reach(rows, depth)
		out.Reached = append(out.Reached, reached...)
		if out.Cut != CutNone {
			return out, nil
		}
	}
	if len(frontier) > 0 {
		out.Cut, err = w.beyond(frontier, CutDepth)
	}
	return out, err
}

func (g *Graph) checkWalk(wq WalkQuery) error {
	if _, err := g.own(wq.From.Kind, "", false); err != nil {
		return err
	}
	if len(wq.Kinds) == 0 {
		return fmt.Errorf("%w: a walk follows at least one kind of edge", ErrBadWrite)
	}
	for _, k := range wq.Kinds {
		if _, ok := g.reg.edge(k); !ok {
			return fmt.Errorf("%w: kind of edge %q", ErrUndeclared, k)
		}
	}
	return nil
}

// walker is one walk under way: the nodes it has reached and how it reads a level.
type walker struct {
	g         *Graph
	q         *recordsdb.Queries
	ctx, wctx context.Context
	org       uuid.UUID
	allowed   []string // the kinds of node the walk may reach; none is all
	held      bool
	wq        WalkQuery
	at        time.Time
	seen      map[uuid.UUID]bool
}

// step reads at most most edges of the walk's kinds out of (or into) the nodes given that end after the walk's time.
func (w *walker) step(ids []uuid.UUID, most int) ([]edgeRow, error) {
	size, serr := int32Of(most)
	if serr != nil {
		return nil, serr
	}
	if len(w.allowed) > 0 {
		return w.stepAmong(ids, size)
	}
	if w.wq.Direction == In {
		rows, err := w.q.GraphFrontierIn(w.wctx, recordsdb.GraphFrontierInParams{OrgID: w.org, NodeIds: ids, Kinds: w.wq.Kinds, At: w.at, Most: size})
		return convert(rows, func(r recordsdb.GraphFrontierInRow) edgeRow { return edgeRow(r) }), err
	}
	return w.q.GraphFrontierOut(w.wctx, recordsdb.GraphFrontierOutParams{OrgID: w.org, NodeIds: ids, Kinds: w.wq.Kinds, At: w.at, Most: size})
}

// stepAmong is step for a walk that may reach only some kinds of node.
func (w *walker) stepAmong(ids []uuid.UUID, size int32) ([]edgeRow, error) {
	far := w.g.farIDs(w.wq.Direction, w.wq.Kinds, w.allowed)
	if w.wq.Direction == In {
		rows, err := w.q.GraphFrontierInAmong(w.wctx, recordsdb.GraphFrontierInAmongParams{OrgID: w.org, NodeIds: ids, FarIds: far, Kinds: w.wq.Kinds, Allowed: w.allowed, At: w.at, Most: size})
		return convert(rows, func(r recordsdb.GraphFrontierInAmongRow) edgeRow { return edgeRow(r) }), err
	}
	rows, err := w.q.GraphFrontierOutAmong(w.wctx, recordsdb.GraphFrontierOutAmongParams{OrgID: w.org, NodeIds: ids, FarIds: far, Kinds: w.wq.Kinds, Allowed: w.allowed, At: w.at, Most: size})
	return convert(rows, func(r recordsdb.GraphFrontierOutAmongRow) edgeRow { return edgeRow(r) }), err
}

// timedOut says whether a statement failed because the walk's time ran out, not its caller's.
func (w *walker) timedOut(err error) bool {
	if w.held {
		return err != nil && tenancy.StatementTimedOut(err)
	}
	return err != nil && w.wctx.Err() != nil && w.ctx.Err() == nil
}

// fresh says whether an edge read leads to a node not yet reached and held at the walk's time.
func (w *walker) fresh(r edgeRow) bool {
	return !w.seen[w.g.end(r, w.wq.Direction)] && !r.BegunAt.After(w.at)
}

// reach marks the nodes the edges read lead to, and returns those reached for the first time.
func (w *walker) reach(rows []edgeRow, depth int) ([]uuid.UUID, []Reached) {
	var next []uuid.UUID
	var reached []Reached
	for _, r := range rows {
		if !w.fresh(r) {
			continue
		}
		id := w.g.end(r, w.wq.Direction)
		w.seen[id] = true
		n := neighbor(r)
		reached = append(reached, Reached{Node: n.Node, ID: id, Depth: depth, Via: n.Edge, NodeEnded: n.NodeEnded})
		if !n.NodeEnded {
			next = append(next, id)
		}
	}
	return next, reached
}

// beyond reads a few edges past where the walk stopped to tell whether it left anything out: cut when one leads to a new node,
// or when as many were read as asked.
func (w *walker) beyond(frontier []uuid.UUID, cut Cut) (Cut, error) {
	rows, err := w.step(frontier, beyondProbe)
	switch {
	case w.timedOut(err):
		return CutTime, nil
	case err != nil:
		return CutNone, err
	case slices.ContainsFunc(rows, w.fresh) || len(rows) == beyondProbe:
		return cut, nil
	}
	return CutNone, nil
}

func (*Graph) end(r edgeRow, d Direction) uuid.UUID {
	if d == In {
		return r.FromID
	}
	return r.ToID
}

// The four kinds of change, in the order a page gives changes of the same time.
const (
	nodeBegun = iota
	nodeEnded
	edgeBegun
	edgeEnded
	streams
)

// changeItem is one change read from a stream, with the stream and the id of its span for the order of the page.
type changeItem struct {
	c      Change
	stream int
	id     uuid.UUID
}

// changePosition is where a page of changes begins: at the query's From, in the last stream, after every id; a cursor moves it.
func changePosition(cq ChangeQuery) (at time.Time, stream int, after uuid.UUID, err error) {
	at, stream, after = cq.From, streams, uuid.Max
	if cq.After == "" {
		return at, stream, after, nil
	}
	parts, err := decodeCursor(cq.After, 3)
	if err != nil {
		return time.Time{}, 0, uuid.Nil, err
	}
	if at, err = parseMicros(parts[0]); err != nil {
		return time.Time{}, 0, uuid.Nil, err
	}
	if stream, err = strconv.Atoi(parts[1]); err != nil || stream < 0 || stream >= streams {
		return time.Time{}, 0, uuid.Nil, ErrBadCursor
	}
	if after, err = uuid.Parse(parts[2]); err != nil {
		return time.Time{}, 0, uuid.Nil, ErrBadCursor
	}
	return at, stream, after, nil
}

// streamChanges reads one stream of changes: the nodes or the edges that began or ended in the window the page names.
func streamChanges(ctx context.Context, q *recordsdb.Queries, s int, p recordsdb.GraphNodesBegunParams) ([]changeItem, error) {
	switch s {
	case nodeBegun, nodeEnded:
		return nodeChanges(ctx, q, s, p)
	default:
		return edgeChanges(ctx, q, s, p)
	}
}

// nodeChanges reads the stream of nodes that began (s is nodeBegun) or ended (s is nodeEnded) in the window.
func nodeChanges(ctx context.Context, q *recordsdb.Queries, s int, p recordsdb.GraphNodesBegunParams) ([]changeItem, error) {
	var rows []recordsdb.GraphNodesBegunRow
	var err error
	if s == nodeBegun {
		rows, err = q.GraphNodesBegun(ctx, p)
	} else {
		var got []recordsdb.GraphNodesEndedRow
		got, err = q.GraphNodesEnded(ctx, recordsdb.GraphNodesEndedParams(p))
		for _, r := range got {
			rows = append(rows, recordsdb.GraphNodesBegunRow(r))
		}
	}
	var items []changeItem
	for _, r := range rows {
		n := NodeSpan{Ref: Ref{Kind: r.KindName, Key: r.Key}, ID: r.NodeID, Props: json.RawMessage(r.Props), How: How(r.How), Writer: r.Writer, Operation: r.Operation,
			Request: r.Request, EndedBy: deref(r.EndedRequest), Begun: r.BegunAt, Ended: ended(r.EndsAt)}
		c := Change{At: n.Begun, Began: true, Node: &n}
		if s == nodeEnded {
			c.At, c.Began = *n.Ended, false
		}
		items = append(items, changeItem{c: c, stream: s, id: r.ID})
	}
	return items, err
}

// edgeChanges reads the stream of edges that began (s is edgeBegun) or ended (s is edgeEnded) in the window.
func edgeChanges(ctx context.Context, q *recordsdb.Queries, s int, p recordsdb.GraphNodesBegunParams) ([]changeItem, error) {
	var rows []recordsdb.GraphEdgesBegunRow
	var err error
	if s == edgeBegun {
		rows, err = q.GraphEdgesBegun(ctx, recordsdb.GraphEdgesBegunParams(p))
	} else {
		var got []recordsdb.GraphEdgesEndedRow
		got, err = q.GraphEdgesEnded(ctx, recordsdb.GraphEdgesEndedParams(p))
		for _, r := range got {
			rows = append(rows, recordsdb.GraphEdgesBegunRow(r))
		}
	}
	var items []changeItem
	for _, r := range rows {
		e := EdgeSpan{ID: r.ID, Kind: r.KindName, From: r.FromID, To: r.ToID, Props: json.RawMessage(r.Props), How: How(r.How), Writer: r.Writer, Operation: r.Operation,
			Request: r.Request, EndedBy: deref(r.EndedRequest), Begun: r.BegunAt, Ended: ended(r.EndsAt)}
		c := Change{At: e.Begun, Began: true, Edge: &e}
		if s == edgeEnded {
			c.At, c.Began = *e.Ended, false
		}
		items = append(items, changeItem{c: c, stream: s, id: r.ID})
	}
	return items, err
}

// Changes returns a page of what began or ended after From and by Until, nodes and edges, in the order of time (and, at one time,
// nodes before edges, beginnings before ends). Cost: four walks of the indexes of the times from the cursor, each at most a page
// plus one row; nothing is skipped.
func (g *Graph) Changes(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, v Viewer, cq ChangeQuery) (ChangePage, error) {
	if !cq.Until.After(cq.From) {
		return ChangePage{}, fmt.Errorf("%w: until is not after from", ErrBadWrite)
	}
	at, stream, after, err := changePosition(cq)
	if err != nil {
		return ChangePage{}, err
	}
	q, settled, err := g.open(ctx, tx, scope, v)
	if err != nil {
		return ChangePage{}, err
	}
	limit, org := g.limit(cq.Limit), id0(scope)
	pageSize, perr := int32Of(limit + 1)
	if perr != nil {
		return ChangePage{}, perr
	}
	var all []changeItem
	for s := range streams {
		// The position of the cursor in this stream: the same time and a later id when it is the cursor's stream, every id of the same
		// time when the stream comes after it, none when before.
		aid := uuid.Nil
		switch {
		case s == stream:
			aid = after
		case s < stream:
			aid = uuid.Max
		}
		p := recordsdb.GraphNodesBegunParams{OrgID: org, UntilAt: cq.Until, AfterAt: at, AfterID: aid, PageSize: pageSize}
		items, serr := streamChanges(ctx, q, s, p)
		if serr != nil {
			return ChangePage{}, serr
		}
		all = append(all, items...)
	}
	slices.SortFunc(all, func(a, b changeItem) int {
		return cmp.Or(a.c.At.Compare(b.c.At), cmp.Compare(a.stream, b.stream), slices.Compare(a.id[:], b.id[:]))
	})
	page := ChangePage{SettledBefore: settled}
	for _, it := range all[:min(len(all), limit)] {
		page.Items = append(page.Items, it.c)
	}
	if len(all) > limit {
		last := all[limit-1]
		page.Next = encodeCursor(micros(last.c.At), strconv.Itoa(last.stream), last.id.String())
	}
	return page, nil
}
