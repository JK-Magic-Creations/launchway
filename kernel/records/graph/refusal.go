package graph

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// KindRefused is the kind of the entry the graph records when it refuses an edge for having had the most spans it may (ErrTooManySpans).
const KindRefused entry.Kind = "graph.edge.refused"

// EntryKinds are the kinds of entry the graph writes.
func EntryKinds() []entry.Spec {
	return []entry.Spec{{
		Kind:    KindRefused,
		Explain: "The graph refused to begin another span of an edge that has had the most spans it may; the edge stays refused until an operator resets or compacts its spans.",
		Fields:  []entry.Field{{Name: "owner", Type: entry.FieldString, Max: 40}, {Name: "edge_kind", Type: entry.FieldString, Max: 80}},
	}}
}

// DeclareKinds declares the graph's kinds of entry in the registry.
func DeclareKinds(reg *entry.Registry) error { return reg.Declare("graph", EntryKinds()...) }

// Door opens a transaction of its own, bound to an Organization, for the work of one function: the directory door of the cell
// implements it.
type Door interface {
	Org(ctx context.Context, org uuid.UUID, readOnly bool, fn func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error) error
}

// Trail is where the graph records what it refused, in a unit of its own that does not depend on the caller's: the caller's
// transaction ends with the error, and the record of the refusal must stay.
type Trail struct {
	// Context is the context the records run in: the server's own, never one a write was given, which belongs to the caller's
	// transaction (a transaction cannot be opened inside another's context) and ends with the caller's request.
	Context  context.Context
	Door     Door
	Recorder entry.Recorder
}

// Option is a setting of the graph that is not a limit.
type Option func(*Graph)

// WithLogger gives the graph the logger it reports a refused edge to (the default logger when none).
func WithLogger(l *slog.Logger) Option {
	return func(g *Graph) {
		if l != nil {
			g.log = l
		}
	}
}

// WithTrail makes the graph record each edge it refuses for too many spans as an entry (KindRefused) of the Organization, in a
// transaction of its own.
func WithTrail(t Trail) Option { return func(g *Graph) { g.trail = &t } }

const (
	// refusalsInFlight is how many records of a refusal may wait at once; a refusal past it is counted and logged, and its entry is
	// not written (it would be the same entry again: an edge refused is refused until an operator acts).
	refusalsInFlight = 16
	// refusalGrace is how long the record of a refusal may take.
	refusalGrace = 10 * time.Second
)

// SpansRefused is how many writes this graph has refused for too many spans of an edge since it started: the counter of the metric.
func (g *Graph) SpansRefused() int64 { return g.refused.Load() }

// Drain waits for the records of refusals that are under way, or for the context to end.
func (g *Graph) Drain(ctx context.Context) error {
	done := make(chan struct{})
	go func() { g.pending.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// refuse counts and reports a write refused for an edge that has had the most spans it may: a log line that names the
// Organization, the owner and the kind of edge (never a key or a property), and the record of it as an entry. The relation stays
// refused until an operator resets or compacts the spans of the edge: every later write of it is refused the same way.
func (g *Graph) refuse(ctx context.Context, org uuid.UUID, owner, edgeKind string) {
	g.refused.Add(1)
	g.log.WarnContext(ctx, "graph: an edge has had the most spans it may and is refused; it stays refused until an operator resets or compacts its spans",
		"organization", org, "owner", owner, "edge_kind", edgeKind)
	if g.trail == nil {
		return
	}
	select {
	case g.slots <- struct{}{}:
	default:
		g.log.WarnContext(ctx, "graph: the record of a refused edge was not written: too many are waiting", "organization", org, "owner", owner, "edge_kind", edgeKind)
		return
	}
	g.pending.Add(1)
	spawn.Go(g.trail.Context, "graph.refusal", func(ctx context.Context) error {
		defer func() { <-g.slots; g.pending.Done() }()
		ctx, cancel := context.WithTimeout(ctx, refusalGrace)
		defer cancel()
		err := g.recordRefusal(ctx, org, owner, edgeKind)
		if err != nil {
			g.log.ErrorContext(ctx, "graph: the record of a refused edge failed", "organization", org, "owner", owner, "edge_kind", edgeKind, "error", err)
		}
		return err
	})
}

// recordRefusal writes the entry in a transaction of its own, in the system's name.
func (g *Graph) recordRefusal(ctx context.Context, org uuid.UUID, owner, edgeKind string) error {
	ctx = entry.WithActor(ctx, entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob})
	ctx = entry.WithCall(ctx, entry.Call{Operation: "graph.write", Request: uuid.NewString()})
	return g.trail.Door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		return g.trail.Recorder.Record(ctx, tx, scope, entry.Entry{Kind: KindRefused, Outcome: entry.Failed,
			Target: entry.Ref{Kind: "graph.edge_kind", ID: uuid.NewSHA1(org, []byte(edgeKind))},
			Facts:  map[string]any{"owner": owner, "edge_kind": edgeKind}})
	})
}
