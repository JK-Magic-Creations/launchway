package graph

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/internal/recordsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Err is an error of this package.
type Err string

func (e Err) Error() string { return string(e) }

const (
	// ErrDeclaration means a declaration of kinds is refused (see Registry.Declare).
	ErrDeclaration Err = "graph: declaration refused"
	// ErrUndeclared means a write names a kind nobody declared.
	ErrUndeclared Err = "graph: undeclared kind"
	// ErrNotYourKind means a writer writes a kind of node or edge, or removes a node, of a kind another owner declared.
	ErrNotYourKind Err = "graph: kind of another owner"
	// ErrBadWrite means a write breaks the declaration of its kind: a key, a property, an end of an edge, a duplicate.
	ErrBadWrite Err = "graph: write refused"
	// ErrReserved means a write says it was derived by a model (AI), which no writer may say yet.
	ErrReserved Err = "graph: how is reserved"
	// ErrTooLarge means a batch holds more than the setting MaxBatch allows.
	ErrTooLarge Err = "graph: batch too large"
	// ErrNoNode means an edge names an end that is not a node holding now.
	ErrNoNode Err = "graph: no such node"
	// ErrTooManyEdges means the removal of a node would end more edges than MaxEndedByRemove: end them first, in batches.
	ErrTooManyEdges Err = "graph: too many edges to end at once"
	// ErrTooManySpans means a write would begin a span of an edge that already has the most it may have (the setting MaxEdgeSpans): an
	// edge that comes and goes too often is refused, never silently kept or dropped.
	ErrTooManySpans Err = "graph: too many spans of one edge"
	// ErrStillHeld means a removal of a node that something still holds in place: an edge of a kernel part (the register of Projects
	// still places the resource the node stands for: take it out of the register first), or evidence of the remover's own (a scope
	// about the node, or one that says an edge of it: drop those scopes first, Units.DropIn).
	ErrStillHeld Err = "graph: node still held"
	// ErrNoCall means the write has no call (operation and request) to carry: every span names the call that recorded it.
	ErrNoCall Err = "graph: no call"
	// ErrNoTransaction means Write was given no transaction.
	ErrNoTransaction Err = "graph: no transaction"
	// ErrReadOnly means a write in a read-only unit of work.
	ErrReadOnly Err = "graph: read-only work"
	// ErrNotReady means the graph was made with a catalog that is not sealed, or settings out of bounds.
	ErrNotReady Err = "graph: not ready"
)

// Settings are the limits of the graph. Each has a default (Defaults) and a ceiling the tables also hold.
type Settings struct {
	// MaxBatch is the most nodes, edges, ends and removals one write holds together.
	MaxBatch int
	// MaxKeyBytes is the longest key of a node (ceiling 512, the table's).
	MaxKeyBytes int
	// MaxPropsBytes is the most bytes the properties of one node or edge take as JSON (ceiling 8192, the table's).
	MaxPropsBytes int
	// MaxStringBytes is the longest string property whose kind gives no Max.
	MaxStringBytes int
	// MaxEndedByRemove is the most edges the removal of the nodes of one write ends.
	MaxEndedByRemove int
	// ReopenGap is how long an edge may have been gone and be written again with the same properties and how for its last span to
	// hold again, with no row added. It is off unless set (nil, the default, and Gap(0) alike: every gap is a span of its own),
	// because a reopened span says the edge held through the gap: a read at a time inside it answers so, and a follower of Changes
	// is told nothing. A kind with KeepsEveryGap is never reopened whatever this says. A negative gap, or one past an hour, is
	// refused (ErrNotReady).
	ReopenGap *time.Duration
	// MaxScopeRows is the most pieces of evidence one scope holds, and MaxScopeBytes the most bytes of their text (ErrScopeFull
	// past either). MaxScopes is the most open scopes one Organization has that said something (ErrTooManyScopes).
	MaxScopeRows  int
	MaxScopeBytes int64
	MaxScopes     int
	// KeepClosedScopes is how long a scope that holds nothing, and the node it is about, have been left before the scope's row is removed.
	KeepClosedScopes time.Duration
	// MaxEdgeSpans is the most spans one edge (a kind and its two ends) may have; a write past it is refused (ErrTooManySpans).
	MaxEdgeSpans int
	// Page is the items of a page of a read that asks for none; MaxPage the most it may ask for.
	Page, MaxPage int
	// WalkDepth, WalkRows and WalkTime are the budget of a walk that asks for none: the most steps from its start, the most edges
	// it reads and the longest it runs. MaxWalkDepth, MaxWalkRows and MaxWalkTime are the most a walk may ask for.
	WalkDepth, MaxWalkDepth int
	WalkRows, MaxWalkRows   int
	WalkTime, MaxWalkTime   time.Duration
}

// Ceilings of the settings: the bounds the tables hold whatever the settings say.
const (
	CeilingKeyBytes   = 512
	CeilingPropsBytes = 8192
)

// Gap is a ReopenGap of d, for Settings.ReopenGap: Gap(0) keeps every gap.
func Gap(d time.Duration) *time.Duration { return &d }

// Defaults are the settings a server has unless its configuration says otherwise.
func Defaults() Settings {
	return Settings{MaxBatch: 1000, MaxKeyBytes: CeilingKeyBytes, MaxPropsBytes: 5120, MaxStringBytes: 1024, MaxEndedByRemove: 10000, ReopenGap: Gap(0), MaxEdgeSpans: 1000, MaxScopeRows: 200000, MaxScopeBytes: 100 << 20, MaxScopes: 100000, KeepClosedScopes: 7 * 24 * time.Hour,
		Page: 100, MaxPage: 1000, WalkDepth: 8, MaxWalkDepth: 64, WalkRows: 2000, MaxWalkRows: 50000, WalkTime: 5 * time.Second, MaxWalkTime: time.Minute}
}

// withDefaults gives each setting left at zero its default.
func (s Settings) withDefaults() Settings {
	d := Defaults()
	for _, f := range []struct{ v, d *int }{
		{&s.MaxBatch, &d.MaxBatch}, {&s.MaxKeyBytes, &d.MaxKeyBytes}, {&s.MaxPropsBytes, &d.MaxPropsBytes}, {&s.MaxStringBytes, &d.MaxStringBytes},
		{&s.Page, &d.Page}, {&s.MaxScopeRows, &d.MaxScopeRows}, {&s.MaxScopes, &d.MaxScopes}, {&s.MaxPage, &d.MaxPage}, {&s.WalkDepth, &d.WalkDepth}, {&s.MaxWalkDepth, &d.MaxWalkDepth}, {&s.WalkRows, &d.WalkRows}, {&s.MaxWalkRows, &d.MaxWalkRows},
	} {
		if *f.v == 0 {
			*f.v = *f.d
		}
	}
	if s.MaxEndedByRemove == 0 {
		s.MaxEndedByRemove = d.MaxEndedByRemove
	}
	if s.MaxScopeBytes == 0 {
		s.MaxScopeBytes = d.MaxScopeBytes
	}
	if s.KeepClosedScopes == 0 {
		s.KeepClosedScopes = d.KeepClosedScopes
	}
	if s.MaxEdgeSpans == 0 {
		s.MaxEdgeSpans = d.MaxEdgeSpans
	}
	if s.ReopenGap == nil {
		s.ReopenGap = d.ReopenGap
	} else {
		s.ReopenGap = Gap(*s.ReopenGap) // the settings own their gap: the caller's pointer is not kept
	}
	if s.WalkTime == 0 {
		s.WalkTime = d.WalkTime
	}
	if s.MaxWalkTime == 0 {
		s.MaxWalkTime = d.MaxWalkTime
	}
	return s
}

func (s Settings) valid() bool {
	return s.validReads() && s.validWrites() && s.validEvidence()
}

// validReads says whether the limits of the reads are in range: the pages and the walks.
func (s Settings) validReads() bool {
	return s.Page >= 1 && s.Page <= s.MaxPage && s.MaxPage <= 10000 && s.WalkDepth >= 1 && s.WalkDepth <= s.MaxWalkDepth && s.MaxWalkDepth <= 1024 &&
		s.WalkRows >= 1 && s.WalkRows <= s.MaxWalkRows && s.MaxWalkRows <= 1000000 && s.WalkTime > 0 && s.WalkTime <= s.MaxWalkTime && s.MaxWalkTime <= 10*time.Minute
}

func (s Settings) validEvidence() bool {
	return s.MaxScopeRows >= 1 && s.MaxScopeRows <= 1000000 && s.MaxScopeBytes >= 1 && s.MaxScopeBytes <= 1<<30 && s.MaxScopes >= 1 && s.MaxScopes <= 10000000 && s.KeepClosedScopes > 0
}

// validWrites says whether the limits of the writes are in range: the batches, the keys, the properties and the removals.
func (s Settings) validWrites() bool {
	return s.MaxBatch >= 1 && s.MaxBatch <= 100000 && s.MaxKeyBytes >= 1 && s.MaxKeyBytes <= CeilingKeyBytes &&
		s.MaxPropsBytes >= 2 && s.MaxPropsBytes <= CeilingPropsBytes && s.MaxStringBytes >= 1 && s.MaxStringBytes <= s.MaxPropsBytes &&
		s.MaxEndedByRemove >= 0 && s.MaxEndedByRemove <= 1000000 && s.MaxEdgeSpans >= 1 && s.MaxEdgeSpans <= 1000000 && s.ReopenGap != nil && *s.ReopenGap >= 0 && *s.ReopenGap <= time.Hour
}

// Graph is the software graph's part of the records store: the write path, and the reads.
type Graph struct {
	reg *Registry
	set Settings
	ids func() (uuid.UUID, error)
	// log, trail, refused, slots and tasks are the report of an edge refused for too many spans (refusal.go).
	log     *slog.Logger
	trail   *Trail
	refused atomic.Int64
	slots   chan struct{}
	mu      sync.Mutex
	tasks   []*refusalTask
}

// New makes the graph on a sealed catalog of kinds, with the settings given (a setting left at zero is its default).
func New(reg *Registry, set Settings, opts ...Option) (*Graph, error) {
	set = set.withDefaults()
	if reg == nil || !reg.isSealed() || !set.valid() {
		return nil, ErrNotReady
	}
	g := &Graph{reg: reg, set: set, ids: uuid.NewV7, log: slog.Default(), slots: make(chan struct{}, refusalsInFlight)}
	for _, o := range opts {
		o(g)
	}
	return g, nil
}

// Settings are the graph's limits.
func (g *Graph) Settings() Settings { return g.set }

// namespace is the namespace of the ids of nodes (RFC 9562 name-based ids): 6f1d7c3e-2b8a-5e44-9c1d-3a7b5e2f0c91.
func namespace() uuid.UUID {
	return uuid.UUID{0x6f, 0x1d, 0x7c, 0x3e, 0x2b, 0x8a, 0x5e, 0x44, 0x9c, 0x1d, 0x3a, 0x7b, 0x5e, 0x2f, 0x0c, 0x91}
}

// NodeID is the id of the node of a kind and a key in an Organization: the same on every server and in every write, so the same
// thing recorded twice is one node, and an edge names its ends without reading them.
func NodeID(org uuid.UUID, kind, key string) uuid.UUID {
	name := make([]byte, 0, 16+len(kind)+1+len(key))
	name = append(append(append(append(name, org[:]...), kind...), 0), key...)
	return uuid.NewSHA1(namespace(), name)
}

// Ref names a node by its kind and key.
type Ref struct{ Kind, Key string }

// Node is a node to record: it holds from now with these properties, until its properties change or it is removed.
type Node struct {
	Ref
	Props map[string]any
	How   How
}

// Edge is an edge to record, from one node to another.
type Edge struct {
	Kind     string
	From, To Ref
	Props    map[string]any
	How      How
}

// EdgeEnd names an edge that no longer holds.
type EdgeEnd struct {
	Kind     string
	From, To Ref
}

// Batch is one write: nodes are recorded first, then edges, then the ends of edges, then the removals of nodes, which end every
// edge still holding to or from them.
type Batch struct {
	Nodes   []Node
	Edges   []Edge
	Ends    []EdgeEnd
	Removes []Ref
}

func (b Batch) size() int { return len(b.Nodes) + len(b.Edges) + len(b.Ends) + len(b.Removes) }

// Result counts what a write changed: spans begun, spans ended, and spans changed in place (begun earlier in the same transaction).
// A write that repeats what holds changes nothing.
type Result struct {
	NodesBegun, NodesEnded, NodesChanged int64
	EdgesBegun, EdgesEnded, EdgesChanged int64
	// EdgesAtLimit are those of EdgesBegun that had the most spans they may and hold by their last again (evidenced kinds only).
	EdgesAtLimit int64
}

// Changed says whether the write changed anything.
func (r Result) Changed() bool { return r != Result{} }

// Write records a batch in the transaction of a kernel part, bound to the Organization of scope, as the writer named (the part's
// name, which owns the kinds it writes). The call it carries is the context's (entry.WithCall). It is the kernel parts' form: a
// module writes through Units.WriteIn. What it writes is behind the wall and is not bookkeeping: the transaction does not commit
// unless it also records an entry of the ledger (the check at commit, MOD-5).
func (g *Graph) Write(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, writer string, b Batch) (Result, error) {
	if tx == nil {
		return Result{}, ErrNoTransaction
	}
	if err := tenancy.BoundTo(ctx, tx, scope); err != nil {
		return Result{}, err
	}
	call, _ := entry.CallFrom(ctx)
	if err := g.direct(b); err != nil {
		return Result{}, err
	}
	return g.write(ctx, tx, scope.Organization().ID(), writer, call, b)
}

// direct refuses a write of a kind that holds by evidence: only what its sources say makes it hold or end.
func (g *Graph) direct(b Batch) error {
	node := func(kind string) error {
		if d, ok := g.reg.node(kind); ok && d.kind.Evidenced {
			return fmt.Errorf("%w: kind of node %s", ErrEvidenced, kind)
		}
		return nil
	}
	edge := func(kind string) error {
		if d, ok := g.reg.edge(kind); ok && d.kind.Evidenced {
			return fmt.Errorf("%w: kind of edge %s", ErrEvidenced, kind)
		}
		return nil
	}
	var err error
	for _, n := range b.Nodes {
		err = cmp.Or(err, node(n.Kind))
	}
	for _, r := range b.Removes {
		err = cmp.Or(err, node(r.Kind))
	}
	for _, e := range b.Edges {
		err = cmp.Or(err, edge(e.Kind))
	}
	for _, e := range b.Ends {
		err = cmp.Or(err, edge(e.Kind))
	}
	return err
}

// prepared is a batch checked against the catalog and turned into the arrays the statements take.
type prepared struct {
	nodes struct {
		ids, nodeIDs []uuid.UUID
		kinds, keys  []string
		props        [][]byte
		hows         []string
	}
	edges struct {
		ids, from, to []uuid.UUID
		outFar, inFar []uuid.UUID
		kinds         []string
		props         [][]byte
		hows          []string
	}
	ends struct {
		from, to []uuid.UUID
		kinds    []string
	}
	ends2   map[uuid.UUID]Ref
	removes []uuid.UUID
	outIDs  []uuid.UUID
	outK    []string
	inIDs   []uuid.UUID
	inK     []string
}

func (g *Graph) write(ctx context.Context, tx tenancy.Tx, org uuid.UUID, writer string, call entry.Call, b Batch) (Result, error) {
	if call.Operation == "" || call.Request == "" {
		return Result{}, ErrNoCall
	}
	if n := b.size(); n > g.set.MaxBatch {
		return Result{}, fmt.Errorf("%w: %d items, at most %d", ErrTooLarge, n, g.set.MaxBatch)
	} else if n == 0 {
		return Result{}, nil
	}
	p, err := g.prepare(org, writer, b)
	if err != nil {
		return Result{}, err
	}
	q := recordsdb.New(tx)
	var r Result
	if len(p.nodes.nodeIDs) > 0 {
		if err = g.writeNodes(ctx, q, org, writer, call, p, &r); err != nil {
			return Result{}, err
		}
	}
	if len(p.edges.ids) > 0 {
		if err = g.writeEdges(ctx, q, org, writer, call, p, &r); err != nil {
			return Result{}, err
		}
	}
	if len(p.ends.kinds) > 0 {
		if err = endListedEdges(ctx, q, org, writer, call, p, &r); err != nil {
			return Result{}, err
		}
	}
	if len(p.removes) > 0 {
		if err = g.remove(ctx, q, org, writer, call, p, &r); err != nil {
			return Result{}, err
		}
	}
	return r, nil
}

// writeTries is the most times a write of a batch is made again because another transaction wrote the same things while it did.
const writeTries = 3

// errLate is what a write answers when a transaction that began after this one has written the same node or edge: this one's now()
// is before what that one left, so the unit of work has to run again. It is a conflict (tenancy.IsConflicting).
func errLate(what string) error {
	return tenancy.RunAgain("a transaction that began later has written the same " + what)
}

// writeNodes ends the spans of the nodes that change and begins the spans of all the nodes of the batch. A node another transaction
// recorded while this one did is not written over in silence: the batch is looked at again after the write, and written again until
// it holds as given.
func (g *Graph) writeNodes(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, p *prepared, r *Result) error {
	if err := g.endStaleEdges(ctx, q, org, writer, call, p, r); err != nil {
		return err
	}
	for range writeTries {
		changed, err := q.ChangeNodesBegunHere(ctx, recordsdb.ChangeNodesBegunHereParams{OrgID: org, NodeIds: p.nodes.nodeIDs, Props: p.nodes.props, Hows: p.nodes.hows, Writer: writer, Request: call.Request})
		if err != nil {
			return err
		}
		ended, err := q.EndChangedNodes(ctx, recordsdb.EndChangedNodesParams{OrgID: org, NodeIds: p.nodes.nodeIDs, Props: p.nodes.props, Hows: p.nodes.hows, Writer: writer, Request: call.Request})
		if err != nil {
			return err
		}
		begun, err := q.InsertNodes(ctx, recordsdb.InsertNodesParams{OrgID: org, Writer: writer, Operation: call.Operation, Request: call.Request,
			Ids: p.nodes.ids, NodeIds: p.nodes.nodeIDs, Kinds: p.nodes.kinds, Keys: p.nodes.keys, Props: p.nodes.props, Hows: p.nodes.hows})
		if err != nil {
			return err
		}
		r.NodesChanged, r.NodesEnded, r.NodesBegun = r.NodesChanged+changed, r.NodesEnded+ended, r.NodesBegun+begun
		left, err := q.NodesNotAsGiven(ctx, recordsdb.NodesNotAsGivenParams{OrgID: org, NodeIds: p.nodes.nodeIDs, Props: p.nodes.props, Hows: p.nodes.hows})
		if err != nil {
			return err
		}
		if len(left) == 0 {
			return nil
		}
		if slices.ContainsFunc(left, func(l recordsdb.NodesNotAsGivenRow) bool { return l.IsLate }) {
			return errLate("node")
		}
	}
	return tenancy.RunAgain("other transactions kept writing the same nodes")
}

// writeEdges refuses a batch whose edges name a node that holds no span now, then ends the spans of the edges that change and
// begins the spans of all the edges of the batch.
func (g *Graph) writeEdges(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, p *prepared, r *Result) error {
	missing, err := missingNodes(ctx, q, org, endsOf(p))
	if err != nil {
		return err
	}
	if len(missing) > 0 {
		ref := p.ends2[missing[0]]
		return fmt.Errorf("%w: %s %q holds no span now", ErrNoNode, ref.Kind, ref.Key)
	}
	for range writeTries {
		if err = g.writeEdgesOnce(ctx, q, org, writer, call, p, r); err != nil {
			return err
		}
		left, err := q.EdgesNotAsGiven(ctx, recordsdb.EdgesNotAsGivenParams{OrgID: org, FromIds: p.edges.from, Kinds: p.edges.kinds, ToIds: p.edges.to, Props: p.edges.props, Hows: p.edges.hows})
		if err != nil {
			return err
		}
		if len(left) == 0 {
			return nil
		}
		if slices.Contains(left, true) {
			return errLate("edge")
		}
	}
	return tenancy.RunAgain("other transactions kept writing the same edges")
}

// missingNodes are those of the nodes given that hold no span. A node changed by a transaction that committed while the statement
// waited for it has no span the statement can see (the one it saw has ended, and the next began after it), so those missing are
// asked for again, each time in a new statement, and only those still missing are answered.
func missingNodes(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, ids []uuid.UUID) (missing []uuid.UUID, err error) {
	missing = ids
	for try := 0; try < writeTries && len(missing) > 0 && err == nil; try++ {
		missing, err = q.MissingNodes(ctx, recordsdb.MissingNodesParams{OrgID: org, NodeIds: missing})
	}
	return missing, err
}

// lockNodes locks the span that holds of each node given. A node changed by a transaction that committed while the statement
// waited for it has no span the statement can see, as in missingNodes, so those not locked are asked for again, each time in a
// new statement, until a statement after the first finds no more: the rest hold nothing.
func lockNodes(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, ids []uuid.UUID) error {
	for try := 0; try < writeTries && len(ids) > 0; try++ {
		got, err := q.LockNodes(ctx, recordsdb.LockNodesParams{OrgID: org, NodeIds: ids})
		if err != nil || (len(got) == 0 && try > 0) {
			return err
		}
		locked := make(map[uuid.UUID]bool, len(got))
		for _, n := range got {
			locked[n] = true
		}
		ids = slices.DeleteFunc(slices.Clone(ids), func(n uuid.UUID) bool { return locked[n] })
	}
	return nil
}

// writeEdgesOnce is one pass of writeEdges over the batch.
func (g *Graph) writeEdgesOnce(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, p *prepared, r *Result) error {
	changed, err := q.ChangeEdgesBegunHere(ctx, recordsdb.ChangeEdgesBegunHereParams{OrgID: org, FromIds: p.edges.from, Kinds: p.edges.kinds, ToIds: p.edges.to, Props: p.edges.props, Hows: p.edges.hows, Writer: writer, Request: call.Request})
	if err != nil {
		return err
	}
	ended, err := q.EndChangedEdges(ctx, recordsdb.EndChangedEdgesParams{OrgID: org, FromIds: p.edges.from, Kinds: p.edges.kinds, ToIds: p.edges.to, Props: p.edges.props, Hows: p.edges.hows, Writer: writer, Request: call.Request})
	if err != nil {
		return err
	}
	var reopened int64
	if gap := *g.set.ReopenGap; gap > 0 { // a gap of none keeps every gap: nothing is reopened
		if reopened, err = g.reopen(ctx, q, org, gap, p); err != nil {
			return err
		}
	}
	held, err := g.holdToTheSpanLimit(ctx, q, org, writer, p)
	if err != nil {
		return err
	}
	r.EdgesAtLimit += held
	begun, err := q.InsertEdges(ctx, recordsdb.InsertEdgesParams{OrgID: org, Writer: writer, Operation: call.Operation, Request: call.Request,
		Ids: p.edges.ids, FromIds: p.edges.from, Kinds: p.edges.kinds, ToIds: p.edges.to, Props: p.edges.props, Hows: p.edges.hows,
		OutFarIds: p.edges.outFar, InFarIds: p.edges.inFar})
	if err != nil {
		return err
	}
	r.EdgesChanged, r.EdgesEnded, r.EdgesBegun = r.EdgesChanged+changed, r.EdgesEnded+ended, r.EdgesBegun+begun+reopened+held
	return nil
}

// reopen reopens the edges of the batch that may be: those of the kinds that do not keep every gap.
func (g *Graph) reopen(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, gap time.Duration, p *prepared) (int64, error) {
	a := recordsdb.ReopenEdgesParams{OrgID: org, GapSeconds: gap.Seconds()}
	for i, k := range p.edges.kinds {
		if d, ok := g.reg.edge(k); ok && d.kind.KeepsEveryGap {
			continue
		}
		a.FromIds, a.Kinds, a.ToIds = append(a.FromIds, p.edges.from[i]), append(a.Kinds, k), append(a.ToIds, p.edges.to[i])
		a.Props, a.Hows = append(a.Props, p.edges.props[i]), append(a.Hows, p.edges.hows[i])
	}
	if len(a.Kinds) == 0 {
		return 0, nil
	}
	return q.ReopenEdges(ctx, a)
}

// spanLimit is the edges of a batch whose kinds allow the same most spans, and whether they hold by evidence.
type spanLimit struct {
	most      int
	evidenced bool
}

type edgeGroup struct {
	from, to []uuid.UUID
	kinds    []string
}

// bySpanLimit puts the edges of a batch with those of the same limit, to probe them together: the limit of an edge is its kind's
// when the kind says one, else the setting's.
func (g *Graph) bySpanLimit(p *prepared) map[spanLimit]*edgeGroup {
	groups := map[spanLimit]*edgeGroup{}
	for i, k := range p.edges.kinds {
		limit := spanLimit{most: g.set.MaxEdgeSpans, evidenced: g.holdsByEvidence(k)}
		if d, ok := g.reg.edge(k); ok && d.kind.MaxSpans > 0 {
			limit.most = d.kind.MaxSpans
		}
		gr := groups[limit]
		if gr == nil {
			gr = &edgeGroup{}
			groups[limit] = gr
		}
		gr.from, gr.kinds, gr.to = append(gr.from, p.edges.from[i]), append(gr.kinds, k), append(gr.to, p.edges.to[i])
	}
	return groups
}

// holdToTheSpanLimit keeps every edge of a batch within the most spans it may have. A batch that would begin one more span of an
// edge written directly is refused (and counted, logged and recorded: see refuse): the edge is named in the error, so a writer that
// makes an edge flap is told which, and nothing is written (the caller's transaction ends with the error). An edge that evidence says
// is never refused, or one edge would stop its whole scope from being said: its last span holds again, the gap since it ended is
// lost from its history, and the write says how many did so.
func (g *Graph) holdToTheSpanLimit(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, p *prepared) (held int64, err error) {
	for limit, gr := range g.bySpanLimit(p) {
		most, err := int32Of(limit.most)
		if err != nil {
			return 0, err
		}
		if limit.evidenced {
			n, rerr := q.ReopenEdgesAtTheCap(ctx, recordsdb.ReopenEdgesAtTheCapParams{OrgID: org, FromIds: gr.from, Kinds: gr.kinds, ToIds: gr.to, Most: most})
			if rerr != nil {
				return 0, rerr
			}
			if n > 0 {
				held += n
				g.log.Warn("graph: edges have had the most spans they may; their last span holds again and the gap is not kept",
					"organization", org, "owner", writer, "edges", n)
			}
			continue
		}
		kinds, err := q.EdgeAtTheCap(ctx, recordsdb.EdgeAtTheCapParams{OrgID: org, FromIds: gr.from, Kinds: gr.kinds, ToIds: gr.to, Most: most})
		if err != nil {
			return 0, err
		}
		if len(kinds) > 0 {
			g.refuse(org, writer, kinds[0])
			return 0, fmt.Errorf("%w: an edge of kind %s has had %d spans, the most it may", ErrTooManySpans, kinds[0], limit.most)
		}
	}
	return held, nil
}

// endStaleEdges ends the edges that other owners left pointing at a node that ended, when a write begins that node again: the node
// is a new one, and an edge drawn to the node that was must not hold to it. Only a node that holds no span and had one is looked at
// (one probe each), and at most MaxEndedByRemove edges are ended at once, as a removal does.
func (g *Graph) endStaleEdges(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, p *prepared, r *Result) error {
	again, err := q.RecreatedNodes(ctx, recordsdb.RecreatedNodesParams{OrgID: org, NodeIds: p.nodes.nodeIDs})
	if err != nil || len(again) == 0 {
		return err
	}
	kindOf := make(map[uuid.UUID]string, len(again))
	for i, id := range p.nodes.nodeIDs {
		kindOf[id] = p.nodes.kinds[i]
	}
	var outIDs, inIDs []uuid.UUID
	var outK, inK []string
	for _, id := range again {
		out, in := g.reg.touchingAny(kindOf[id])
		for _, k := range out {
			if !g.holdsByEvidence(k) { // evidence still says it: it holds to the node that is back
				outIDs, outK = append(outIDs, id), append(outK, k)
			}
		}
		for _, k := range in {
			if !g.holdsByEvidence(k) {
				inIDs, inK = append(inIDs, id), append(inK, k)
			}
		}
	}
	ids, err := g.liveEdges(ctx, q, org, outIDs, outK, inIDs, inK)
	if err != nil {
		return err
	}
	return endEdges(ctx, q, org, writer, call, ids, r)
}

// endListedEdges ends the live edges that the batch names to end: those of its kinds, between its ends.
func endListedEdges(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, p *prepared, r *Result) error {
	ids, err := q.LiveEdgeIDs(ctx, recordsdb.LiveEdgeIDsParams{OrgID: org, FromIds: p.ends.from, Kinds: p.ends.kinds, ToIds: p.ends.to})
	if err != nil {
		return err
	}
	return endEdges(ctx, q, org, writer, call, ids, r)
}

// endEdges ends the edges given: one begun in this transaction is deleted, any other ended now.
func endEdges(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, ids []uuid.UUID, r *Result) error {
	if len(ids) == 0 {
		return nil
	}
	gone, err := q.DeleteEdgesBegunHere(ctx, recordsdb.DeleteEdgesBegunHereParams{OrgID: org, Ids: ids, Writer: writer, Request: call.Request})
	if err != nil {
		return err
	}
	ended, err := q.EndEdges(ctx, recordsdb.EndEdgesParams{OrgID: org, Ids: ids, Request: call.Request})
	if err != nil {
		return err
	}
	r.EdgesChanged += gone
	r.EdgesEnded += ended
	return nil
}

// int32Of is n as the int32 a database parameter takes. The settings keep every count far below that, so a larger one is refused
// as too large rather than cut.
func int32Of(n int) (int32, error) {
	if n < 0 || n > math.MaxInt32 {
		return 0, fmt.Errorf("%w: %d does not fit a count", ErrTooLarge, n)
	}
	return int32(n), nil
}

// liveEdges returns the ids of the edges that hold out of the nodes (pairs of node and kind) and into the others, at most
// MaxEndedByRemove of them: more is ErrTooManyEdges.
func (g *Graph) liveEdges(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, outIDs []uuid.UUID, outK []string, inIDs []uuid.UUID, inK []string) ([]uuid.UUID, error) {
	most, mostErr := int32Of(g.set.MaxEndedByRemove + 1)
	if mostErr != nil {
		return nil, mostErr
	}
	var ids []uuid.UUID
	if len(outIDs) > 0 {
		out, err := q.LiveEdgesFrom(ctx, recordsdb.LiveEdgesFromParams{OrgID: org, NodeIds: outIDs, Kinds: outK, Most: most})
		if err != nil {
			return nil, err
		}
		ids = append(ids, out...)
	}
	if len(inIDs) > 0 && len(ids) < int(most) {
		taken, terr := int32Of(len(ids))
		if terr != nil {
			return nil, terr
		}
		in, err := q.LiveEdgesTo(ctx, recordsdb.LiveEdgesToParams{OrgID: org, NodeIds: inIDs, Kinds: inK, Most: most - taken})
		if err != nil {
			return nil, err
		}
		ids = append(ids, in...)
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	ids = slices.Compact(ids) // an edge from a removed node to another removed node is found twice
	if len(ids) > g.set.MaxEndedByRemove {
		return nil, fmt.Errorf("%w: more than %d", ErrTooManyEdges, g.set.MaxEndedByRemove)
	}
	return ids, nil
}

// remove ends the nodes of the batch and every edge of the writer that holds to or from them, within MaxEndedByRemove edges.
func (g *Graph) remove(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, p *prepared, r *Result) error {
	// Locked before the edges are looked at: an edge being written to one of the nodes is seen, or waits and is refused.
	if err := lockNodes(ctx, q, org, p.removes); err != nil {
		return err
	}
	if err := g.refuseHeld(ctx, q, org, p.removes); err != nil {
		return err
	}
	if err := g.refuseSaid(ctx, q, org, writer, p); err != nil {
		return err
	}
	ids, err := g.liveEdges(ctx, q, org, p.outIDs, p.outK, p.inIDs, p.inK)
	if err != nil {
		return err
	}
	if err = endEdges(ctx, q, org, writer, call, ids, r); err != nil {
		return err
	}
	return endSpans(ctx, q, org, writer, call, p.removes, r)
}

// refuseSaid refuses the removal of a node that the remover's own evidence still speaks of: a scope about it, or an edge of it that
// holds by evidence. Ending such an edge would leave its evidence standing, and the edge would never be begun again. What another
// owner says stays, as its other edges do.
func (g *Graph) refuseSaid(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, p *prepared) error {
	said, err := q.NodesStillSaidAbout(ctx, recordsdb.NodesStillSaidAboutParams{OrgID: org, Writer: writer, NodeIds: p.removes})
	if err != nil {
		return err
	}
	if len(said) > 0 {
		return fmt.Errorf("%w: a scope still says something about a node of the batch: drop it first", ErrStillHeld)
	}
	outIDs, outK := g.evidenced(p.outIDs, p.outK)
	inIDs, inK := g.evidenced(p.inIDs, p.inK)
	if len(outK) > 0 {
		out, err := q.LiveEdgesFrom(ctx, recordsdb.LiveEdgesFromParams{OrgID: org, NodeIds: outIDs, Kinds: outK, Most: 1})
		if err != nil || len(out) > 0 {
			return cmp.Or(err, fmt.Errorf("%w: evidence still says an edge out of a node of the batch: drop its scopes first", ErrStillHeld))
		}
	}
	if len(inK) > 0 {
		in, err := q.LiveEdgesTo(ctx, recordsdb.LiveEdgesToParams{OrgID: org, NodeIds: inIDs, Kinds: inK, Most: 1})
		if err != nil || len(in) > 0 {
			return cmp.Or(err, fmt.Errorf("%w: evidence still says an edge into a node of the batch: drop its scopes first", ErrStillHeld))
		}
	}
	return nil
}

// evidenced are the pairs of node and kind of edge, of those given, whose kind holds by evidence.
func (g *Graph) evidenced(ids []uuid.UUID, kinds []string) (outIDs []uuid.UUID, outKinds []string) {
	for i, k := range kinds {
		if g.holdsByEvidence(k) {
			outIDs, outKinds = append(outIDs, ids[i]), append(outKinds, k)
		}
	}
	return outIDs, outKinds
}

func (g *Graph) holdsByEvidence(edgeKind string) bool {
	d, ok := g.reg.edge(edgeKind)
	return ok && d.kind.Evidenced
}

// endNodes ends nodes whose last evidence went, and nothing else: each edge to such a node is evidence of the same scope (a scope
// that says an edge says its ends) and ends with its own, in this page or a later one.
func endNodes(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, ids []uuid.UUID, r *Result) error {
	if call.Operation == "" || call.Request == "" {
		return ErrNoCall
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	if err := lockNodes(ctx, q, org, ids); err != nil {
		return err
	}
	return endSpans(ctx, q, org, writer, call, ids, r)
}

// endSpans ends the nodes given: a span begun in this transaction is deleted, any other ended now.
func endSpans(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, writer string, call entry.Call, ids []uuid.UUID, r *Result) error {
	gone, err := q.DeleteNodesBegunHere(ctx, recordsdb.DeleteNodesBegunHereParams{OrgID: org, NodeIds: ids, Writer: writer, Request: call.Request})
	if err != nil {
		return err
	}
	ended, err := q.EndNodes(ctx, recordsdb.EndNodesParams{OrgID: org, NodeIds: ids, Request: call.Request})
	if err != nil {
		return err
	}
	r.NodesChanged += gone
	r.NodesEnded += ended
	return nil
}

// refuseHeld refuses the removal of a node that an edge of a kind that pins (a kernel part's) still holds: one probe of the key of the
// edges into a node for each node and each such kind.
func (g *Graph) refuseHeld(ctx context.Context, q *recordsdb.Queries, org uuid.UUID, nodes []uuid.UUID) error {
	kinds := g.reg.pinning()
	if len(kinds) == 0 || len(nodes) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(nodes)*len(kinds))
	ks := make([]string, 0, cap(ids))
	for _, n := range nodes {
		for _, k := range kinds {
			ids, ks = append(ids, n), append(ks, k)
		}
	}
	held, err := q.LiveEdgesTo(ctx, recordsdb.LiveEdgesToParams{OrgID: org, NodeIds: ids, Kinds: ks, Most: 1})
	if err != nil {
		return err
	}
	if len(held) > 0 {
		return fmt.Errorf("%w: a node of the batch is still placed in a Project", ErrStillHeld)
	}
	return nil
}

func endsOf(p *prepared) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(p.ends2))
	for id := range p.ends2 {
		out = append(out, id)
	}
	slices.SortFunc(out, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return out
}

// prepare checks a batch against the catalog and the settings, and turns it into arrays. Nothing is written when it refuses.
func (g *Graph) prepare(org uuid.UUID, writer string, b Batch) (*prepared, error) {
	p := &prepared{ends2: map[uuid.UUID]Ref{}}
	for _, step := range []func(uuid.UUID, string, Batch, *prepared) error{g.prepareNodes, g.prepareEdges, g.prepareEnds, g.prepareRemoves} {
		if err := step(org, writer, b, p); err != nil {
			return nil, err
		}
	}
	return p, nil
}

// seen is what a batch said of a node or an edge, to tell a repeat from a conflict.
type seen struct {
	props []byte
	how   How
}

func (g *Graph) prepareNodes(org uuid.UUID, writer string, b Batch, p *prepared) error {
	type nodeRow struct {
		sid, id   uuid.UUID
		kind, key string
		props     []byte
		how       string
	}
	nodes := map[uuid.UUID]seen{}
	rows := make([]nodeRow, 0, len(b.Nodes))
	for _, n := range b.Nodes {
		d, err := g.own(n.Kind, writer, true)
		if err != nil {
			return err
		}
		if err = g.key(n.Ref); err != nil {
			return err
		}
		props, err := g.props(n.Kind, d.kind.Props, n.Props)
		if err != nil {
			return err
		}
		if err = how(n.How); err != nil {
			return err
		}
		id := NodeID(org, n.Kind, n.Key)
		if s, ok := nodes[id]; ok {
			if string(s.props) != string(props) || s.how != n.How {
				return fmt.Errorf("%w: node %s %q twice with different contents", ErrBadWrite, n.Kind, n.Key)
			}
			continue
		}
		nodes[id] = seen{props: props, how: n.How}
		sid, err := g.ids()
		if err != nil {
			return err
		}
		rows = append(rows, nodeRow{sid: sid, id: id, kind: n.Kind, key: n.Key, props: props, how: string(n.How)})
	}
	// Written in the order of the node ids, as edges are in theirs: two transactions that write the same things take them in one
	// order, so neither waits for the other while it is waited for. The span ids were given in the order of the batch, which is the
	// order a reader of the changes is told of them in.
	slices.SortFunc(rows, func(a, b nodeRow) int { return slices.Compare(a.id[:], b.id[:]) })
	for _, r := range rows {
		p.nodes.ids, p.nodes.nodeIDs = append(p.nodes.ids, r.sid), append(p.nodes.nodeIDs, r.id)
		p.nodes.kinds, p.nodes.keys = append(p.nodes.kinds, r.kind), append(p.nodes.keys, r.key)
		p.nodes.props, p.nodes.hows = append(p.nodes.props, r.props), append(p.nodes.hows, r.how)
	}
	return nil
}

func (g *Graph) prepareEdges(org uuid.UUID, writer string, b Batch, p *prepared) error {
	type edgeKey struct {
		from, to uuid.UUID
		kind     string
	}
	type edgeRow struct {
		edgeKey
		sid   uuid.UUID
		out   uuid.UUID
		in    uuid.UUID
		props []byte
		how   string
	}
	edges := map[edgeKey]seen{}
	rows := make([]edgeRow, 0, len(b.Edges))
	for _, e := range b.Edges {
		d, err := g.ownEdge(e.Kind, writer)
		if err != nil {
			return err
		}
		from, to, err := g.ends(d, e.From, e.To, org)
		if err != nil {
			return err
		}
		props, err := g.props(e.Kind, d.kind.Props, e.Props)
		if err != nil {
			return err
		}
		if err = how(e.How); err != nil {
			return err
		}
		k := edgeKey{from, to, e.Kind}
		if s, ok := edges[k]; ok {
			if string(s.props) != string(props) || s.how != e.How {
				return fmt.Errorf("%w: edge %s twice with different contents", ErrBadWrite, e.Kind)
			}
			continue
		}
		edges[k] = seen{props: props, how: e.How}
		p.ends2[from], p.ends2[to] = e.From, e.To
		sid, err := g.ids()
		if err != nil {
			return err
		}
		rows = append(rows, edgeRow{edgeKey: k, sid: sid, out: FarID(e.Kind, e.To.Kind), in: FarID(e.Kind, e.From.Kind), props: props, how: string(e.How)})
	}
	slices.SortFunc(rows, func(a, b edgeRow) int {
		return cmp.Or(slices.Compare(a.from[:], b.from[:]), strings.Compare(a.kind, b.kind), slices.Compare(a.to[:], b.to[:]))
	})
	for _, r := range rows {
		p.edges.ids, p.edges.from, p.edges.to = append(p.edges.ids, r.sid), append(p.edges.from, r.from), append(p.edges.to, r.to)
		p.edges.outFar, p.edges.inFar = append(p.edges.outFar, r.out), append(p.edges.inFar, r.in)
		p.edges.kinds, p.edges.props, p.edges.hows = append(p.edges.kinds, r.kind), append(p.edges.props, r.props), append(p.edges.hows, r.how)
	}
	return nil
}

func (g *Graph) prepareEnds(org uuid.UUID, writer string, b Batch, p *prepared) error {
	for _, e := range b.Ends {
		d, err := g.ownEdge(e.Kind, writer)
		if err != nil {
			return err
		}
		from, to, err := g.ends(d, e.From, e.To, org)
		if err != nil {
			return err
		}
		p.ends.from, p.ends.to, p.ends.kinds = append(p.ends.from, from), append(p.ends.to, to), append(p.ends.kinds, e.Kind)
	}
	return nil
}

func (g *Graph) prepareRemoves(org uuid.UUID, writer string, b Batch, p *prepared) error {
	removed := map[uuid.UUID]bool{}
	for _, ref := range b.Removes {
		if _, err := g.own(ref.Kind, writer, true); err != nil {
			return err
		}
		if err := g.key(ref); err != nil {
			return err
		}
		id := NodeID(org, ref.Kind, ref.Key)
		if removed[id] {
			continue
		}
		removed[id] = true
		p.removes = append(p.removes, id)
		out, in := g.reg.touching(ref.Kind, writer)
		for _, k := range out {
			p.outIDs, p.outK = append(p.outIDs, id), append(p.outK, k)
		}
		for _, k := range in {
			p.inIDs, p.inK = append(p.inIDs, id), append(p.inK, k)
		}
	}
	slices.SortFunc(p.removes, func(a, b uuid.UUID) int { return slices.Compare(a[:], b[:]) })
	return nil
}

// own finds a kind of node and checks the writer owns it.
func (g *Graph) own(kind, writer string, mustOwn bool) (nodeDecl, error) {
	d, ok := g.reg.node(kind)
	switch {
	case !ok:
		return nodeDecl{}, fmt.Errorf("%w: kind of node %q", ErrUndeclared, kind)
	case mustOwn && d.owner != writer:
		return nodeDecl{}, fmt.Errorf("%w: %s writes kind of node %s of %s", ErrNotYourKind, writer, kind, d.owner)
	}
	return d, nil
}

func (g *Graph) ownEdge(kind, writer string) (edgeDecl, error) {
	d, ok := g.reg.edge(kind)
	switch {
	case !ok:
		return edgeDecl{}, fmt.Errorf("%w: kind of edge %q", ErrUndeclared, kind)
	case d.owner != writer:
		return edgeDecl{}, fmt.Errorf("%w: %s writes kind of edge %s of %s", ErrNotYourKind, writer, kind, d.owner)
	}
	return d, nil
}

// ends checks the ends of an edge against its kind and returns their ids. An end may be a node of any owner.
func (g *Graph) ends(d edgeDecl, from, to Ref, org uuid.UUID) (uuid.UUID, uuid.UUID, error) {
	for _, end := range []struct {
		ref   Ref
		kinds []string
		side  string
	}{{from, d.kind.From, "from"}, {to, d.kind.To, "to"}} {
		if _, err := g.own(end.ref.Kind, "", false); err != nil {
			return uuid.Nil, uuid.Nil, err
		}
		if !slices.Contains(end.kinds, end.ref.Kind) {
			return uuid.Nil, uuid.Nil, fmt.Errorf("%w: edge %s does not go %s a %s", ErrBadWrite, d.kind.Name, end.side, end.ref.Kind)
		}
		if err := g.key(end.ref); err != nil {
			return uuid.Nil, uuid.Nil, err
		}
	}
	return NodeID(org, from.Kind, from.Key), NodeID(org, to.Kind, to.Key), nil
}

func (g *Graph) key(r Ref) error {
	if len(r.Key) == 0 || len(r.Key) > g.set.MaxKeyBytes || !plainText(r.Key) {
		return fmt.Errorf("%w: the key of a %s is text of 1 to %d bytes with no control character or direction mark", ErrBadWrite, r.Kind, g.set.MaxKeyBytes)
	}
	return nil
}

func how(h How) error {
	switch {
	case h == AI:
		return ErrReserved
	case !h.valid():
		return fmt.Errorf("%w: how %q is not observed, declared or rule", ErrBadWrite, h)
	}
	return nil
}

// props checks properties against what their kind declares and encodes them as JSON with the keys in order, so equal properties
// are equal bytes.
func (g *Graph) props(kind string, decl []Prop, in map[string]any) ([]byte, error) {
	out := make(map[string]any, len(in))
	for name, v := range in {
		i := slices.IndexFunc(decl, func(p Prop) bool { return p.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("%w: %s declares no property %q", ErrBadWrite, kind, name)
		}
		val, err := g.propValue(kind, name, decl[i], v)
		if err != nil {
			return nil, err
		}
		if val != nil {
			out[name] = val
		}
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	if len(b) > g.set.MaxPropsBytes {
		return nil, fmt.Errorf("%w: the properties of a %s take %d bytes, at most %d", ErrBadWrite, kind, len(b), g.set.MaxPropsBytes)
	}
	return b, nil
}

// propValue is the value of one property as it is stored, or an error when the value does not fit the type the property declares.
// A type the catalogue does not name gives nil: nothing is stored for it.
func (g *Graph) propValue(kind, name string, p Prop, v any) (any, error) {
	bad := fmt.Errorf("%w: %s property %s is a %s", ErrBadWrite, kind, name, p.Type)
	switch p.Type {
	case PropString:
		s, ok := v.(string)
		most := p.Max
		if most == 0 {
			most = g.set.MaxStringBytes
		}
		if !ok || !plainText(s) || len(s) > most {
			return nil, fmt.Errorf("%w of at most %d bytes with no control character or direction mark", bad, most)
		}
		return s, nil
	case PropInt:
		switch n := v.(type) {
		case int:
			return int64(n), nil
		case int32:
			return int64(n), nil
		case int64:
			return n, nil
		default:
			return nil, bad
		}
	case PropBool:
		bv, ok := v.(bool)
		if !ok {
			return nil, bad
		}
		return bv, nil
	case PropTime:
		t, ok := v.(time.Time)
		if !ok || t.IsZero() {
			return nil, bad
		}
		return t.UTC().Format(time.RFC3339Nano), nil
	}
	return nil, nil
}
