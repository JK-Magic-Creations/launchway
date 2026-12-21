package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// graphPart builds the software graph from the kinds the kernel's parts and the modules declare, with the default limits.
// A write of an edge that has had the most spans it may is counted, logged and recorded as an entry of the Organization, in a
// transaction of its own (graph.WithTrail). The records run on the server's base context, which ends after the graph is drained at
// shutdown, not on the signal's context, which ends first: a refusal made during the grace is really written.
func graphPart(trail context.Context, set *module.Set, log *slog.Logger, record graph.RecordFunc) (*graph.Graph, error) {
	g, err := set.NewGraph(graph.Settings{}, graph.WithLogger(log), graph.WithTrail(graph.Trail{Context: trail, Record: record}))
	if err != nil {
		return nil, fmt.Errorf("the graph: %w", err)
	}
	return g, nil
}

// registerParts builds the two parts that keep what the modules declare of what they own: the Projects part, with the kinds of
// resource, and the software graph, with the kinds of node and edge.
func registerParts(base context.Context, a serveArgs, log *slog.Logger, rec *records.Recorder, record graph.RecordFunc, clk clock.Clock, set *module.Set, queue *jobs.Registry) (*projects.Service, *graph.Graph, error) {
	softwareGraph, err := graphPart(base, set, log, record)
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
