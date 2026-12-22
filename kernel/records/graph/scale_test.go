//go:build scale

package graph_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// large is the graph of the release step: a million repositories, five million edges and a hub with twenty thousand more.
var large = shape{nodes: 1_000_000, fanOut: 5, hubEdges: 20_000, ended: 5000}

// The release step (docs/architecture/graph): every statement of every read and write of the graph, at five million edges in one
// Organization with fresh statistics, walks only its indexes. Then the reads run through the package and their rates are logged.
func TestAtFiveMillionEdgesEveryReadWalksOnlyItsIndexes(t *testing.T) {
	w := newWorldWith(t, graph.Settings{}, wall.Pool{MaxConns: scaleWriters + 2})
	w.provePlans(t, large)
	w.readRates(t, large)
}

// readRates runs each read through the package for a while and logs how many it served a second, one at a time.
func (w *world) readRates(t *testing.T, s shape) {
	const runs = 200
	keys := make([]graph.Ref, runs)
	for i := range keys {
		keys[i] = repo(scaleKey(i * 4999 % s.nodes))
	}
	rate := func(name string, fn func(ctx context.Context, tx tenancy.Tx, i int) error) {
		started := time.Now()
		for i := range runs {
			w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error { return fn(ctx, tx, i) })
		}
		t.Logf("%s: %.0f a second", name, runs/time.Since(started).Seconds())
	}
	rate("a node by key", func(ctx context.Context, tx tenancy.Tx, i int) error {
		_, err := w.g.Node(ctx, tx, w.a, anyone{}, keys[i], nil)
		return err
	})
	rate("a page of 100 neighbors of the hub", func(ctx context.Context, tx tenancy.Tx, _ int) error {
		_, err := w.g.Neighbors(ctx, tx, w.a, anyone{}, graph.NeighborQuery{Of: repo("hub"), Kind: "notes.depends_on", Direction: graph.Out})
		return err
	})
	rate("a walk of depth 3 (at most 2000 edges)", func(ctx context.Context, tx tenancy.Tx, i int) error {
		got, err := w.g.Walk(ctx, tx, w.a, anyone{}, graph.WalkQuery{From: keys[i], Kinds: []string{"notes.depends_on"}, Direction: graph.Out, Budget: graph.Budget{Depth: 3}})
		if err == nil && len(got.Reached) == 0 {
			err = fmt.Errorf("a walk from %s reached nothing", keys[i].Key)
		}
		return err
	})
	rate("a page of 100 changes", func(ctx context.Context, tx tenancy.Tx, _ int) error {
		_, err := w.g.Changes(ctx, tx, w.a, anyone{}, graph.ChangeQuery{From: time.Now().Add(-time.Hour), Until: time.Now()})
		return err
	})
}
