package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// graphPart builds the software graph from the kinds the kernel's parts and the modules declare, with the default limits.
// A write of an edge that has had the most spans it may is counted, logged and recorded as an entry of the Organization, in a
// transaction of its own (graph.WithTrail).
func graphPart(ctx context.Context, set *module.Set, log *slog.Logger, rec entry.Recorder, door graph.Door) (*graph.Graph, error) {
	g, err := set.NewGraph(graph.Settings{}, graph.WithLogger(log), graph.WithTrail(graph.Trail{Context: ctx, Door: door, Recorder: rec}))
	if err != nil {
		return nil, fmt.Errorf("the graph: %w", err)
	}
	return g, nil
}

// cellDoor opens the transactions of the graph's own records: one bound to the Organization with an id, for the single entry of a
// refused edge. It reads the Organization from the cell and acts on no other.
type cellDoor struct{ cell *admin.Cell }

// Org runs fn in a transaction of its own on the Organization (graph.Door).
func (d cellDoor) Org(ctx context.Context, org uuid.UUID, readOnly bool, fn func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error) error {
	o, err := d.cell.GetByID(ctx, org)
	if err != nil {
		return err
	}
	scope := admin.OrgScope(o)
	return tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: readOnly}, func(ctx context.Context, tx tenancy.Tx) error { return fn(ctx, tx, scope) })
}

// registerParts builds the two parts that keep what the modules declare of what they own: the Projects part, with the kinds of
// resource, and the software graph, with the kinds of node and edge.
func registerParts(ctx context.Context, a serveArgs, log *slog.Logger, rec *records.Recorder, door graph.Door, clk clock.Clock, set *module.Set, queue *jobs.Registry) (*projects.Service, *graph.Graph, error) {
	softwareGraph, err := graphPart(ctx, set, log, rec, door)
	if err != nil {
		return nil, nil, err
	}
	places, err := projectsPart(a, rec, clk, set, softwareGraph)
	if err != nil {
		return nil, nil, err
	}
	if err = places.RegisterJobs(queue, 0); err != nil {
		return nil, nil, err
	}
	return places, softwareGraph, nil
}
