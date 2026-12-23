package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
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
func registerParts(base context.Context, a serveArgs, log *slog.Logger, rec *records.Recorder, record graph.RecordFunc, clk clock.Clock, set *module.Set, reg *operate.Registry, cell *admin.Cell, queue enqueuer) (*projects.Service, *graph.Graph, error) {
	softwareGraph, err := graphPart(base, set, log, record)
	if err != nil {
		return nil, nil, err
	}
	places, err := projectsPart(a, rec, clk, set, softwareGraph)
	if err != nil {
		return nil, nil, err
	}
	if err = places.RegisterJobs(jobs.RegistryOf(reg), 0); err != nil {
		return nil, nil, err
	}
	build, err := buildOfThisProgram()
	if err != nil {
		return nil, nil, fmt.Errorf("the build of this server: %w", err)
	}
	look := newResweeper(cell, places, clk, places.Limits().SettleDelay, build)
	look.fill = softwareGraph.FillFarIDs
	look.look = lookAndPlace(look.look, queue, set.PlaceJobs())
	if err = reg.Singleton(resweepName, look.run); err != nil {
		return nil, nil, fmt.Errorf("the look at every Organization's graph: %w", err)
	}
	return places, softwareGraph, nil
}

// enqueuer is the part of the job queue the look at the Organizations uses.
type enqueuer interface {
	Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error)
}

// lookAndPlace is the look at an Organization followed by the queueing of the modules' jobs that give a place to what has none
// (module.Manifest.PlaceJob): after a change of build, what an older build made is placed too.
func lookAndPlace(look func(context.Context, tenancy.Tx, tenancy.Scope) error, queue enqueuer, kinds []string) func(context.Context, tenancy.Tx, tenancy.Scope) error {
	return func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		if err := look(ctx, tx, scope); err != nil {
			return err
		}
		for _, kind := range kinds {
			if _, err := queue.Enqueue(ctx, tx, scope, kind, nil, jobs.DedupKey(kind)); err != nil {
				return fmt.Errorf("queue %s: %w", kind, err)
			}
		}
		return nil
	}
}
