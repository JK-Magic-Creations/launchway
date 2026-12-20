package main

import (
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// graphPart builds the software graph from the kinds the kernel's parts and the modules declare, with the default limits.
func graphPart(set *module.Set) (*graph.Graph, error) {
	reg, err := set.GraphRegistry(module.KernelGraph())
	if err != nil {
		return nil, fmt.Errorf("the graph's kinds: %w", err)
	}
	g, err := graph.New(reg, graph.Settings{})
	if err != nil {
		return nil, fmt.Errorf("the graph: %w", err)
	}
	return g, nil
}

// registerParts builds the two parts that keep what the modules declare of what they own: the Projects part, with the kinds of
// resource, and the software graph, with the kinds of node and edge.
func registerParts(a serveArgs, rec *records.Recorder, clk clock.Clock, set *module.Set) (*projects.Service, *graph.Graph, error) {
	places, err := projectsPart(a, rec, clk, set)
	if err != nil {
		return nil, nil, err
	}
	softwareGraph, err := graphPart(set)
	if err != nil {
		return nil, nil, err
	}
	return places, softwareGraph, nil
}
