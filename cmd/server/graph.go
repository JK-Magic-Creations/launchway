package main

import (
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// graphPart builds the software graph from the kinds the kernel's parts and the modules declare, with the default limits.
func graphPart(set *module.Set) (*graph.Graph, error) {
	g, err := set.NewGraph(graph.Settings{})
	if err != nil {
		return nil, fmt.Errorf("the graph: %w", err)
	}
	return g, nil
}

// registerParts builds the two parts that keep what the modules declare of what they own: the Projects part, with the kinds of
// resource, and the software graph, with the kinds of node and edge.
func registerParts(a serveArgs, rec *records.Recorder, clk clock.Clock, set *module.Set, queue *jobs.Registry) (*projects.Service, *graph.Graph, error) {
	softwareGraph, err := graphPart(set)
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
