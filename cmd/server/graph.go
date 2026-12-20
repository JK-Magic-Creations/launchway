package main

import (
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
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
