package graph_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// anyone may read the graph; nobody may not.
type anyone struct{}

func (anyone) MayReadGraph(context.Context, tenancy.Scope) error { return nil }

type nobody struct{}

func (nobody) MayReadGraph(context.Context, tenancy.Scope) error { return graph.ErrDenied }

// read runs fn in a read-only transaction of the Organization.
func (w *world) read(scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) {
	w.t.Helper()
	if err := w.door.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, fn); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) node(ref graph.Ref, at *time.Time) (n graph.NodeSpan, err error) {
	w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		n, err = w.g.Node(ctx, tx, w.a, anyone{}, ref, at)
		return nil
	})
	return n, err
}

func (w *world) mustWrite(b graph.Batch) {
	w.t.Helper()
	if _, err := w.write(w.a, b); err != nil {
		w.t.Fatal(err)
	}
}

func repoNode(key, branch string) graph.Node {
	return graph.Node{Ref: repo(key), How: graph.Observed, Props: map[string]any{"branch": branch}}
}

func TestANodeIsFoundByItsKeyNowAndAtATime(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.mustWrite(graph.Batch{Nodes: []graph.Node{repoNode("acme/svc", "one")}})
	first := checkFirstNode(t, w)
	w.mustWrite(graph.Batch{Nodes: []graph.Node{repoNode("acme/svc", "two")}})
	at := checkChangedNode(t, w, first)
	checkRemovedNode(t, w, at)
}

// checkFirstNode says the node a write made is found now, with what it was written with.
func checkFirstNode(t *testing.T, w *world) graph.NodeSpan {
	t.Helper()
	first, err := w.node(repo("acme/svc"), nil)
	if err != nil || !strings.Contains(string(first.Props), "one") || first.Ended != nil || first.How != graph.Observed || first.Writer != "notes" || first.Request == "" {
		t.Fatalf("now: %+v, %v", first, err)
	}
	return first
}

// checkChangedNode says the change is what is found now, and the node as of before it, and as of before it existed. It returns the
// time just before the change.
func checkChangedNode(t *testing.T, w *world, first graph.NodeSpan) time.Time {
	t.Helper()
	now, err := w.node(repo("acme/svc"), nil)
	if err != nil || !strings.Contains(string(now.Props), "two") {
		t.Fatalf("after the change: %+v, %v", now, err)
	}
	at := now.Begun.Add(-time.Microsecond)
	then, err := w.node(repo("acme/svc"), &at)
	if err != nil || !strings.Contains(string(then.Props), "one") || then.Ended == nil || !then.Ended.Equal(now.Begun) {
		t.Fatalf("as of before the change: %+v, %v", then, err)
	}
	before := first.Begun.Add(-time.Microsecond)
	if _, err := w.node(repo("acme/svc"), &before); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("as of before it existed: %v", err)
	}
	return at
}

// checkRemovedNode says a removed node is not found now, is found as of a time it held, and that an unknown one is not found.
func checkRemovedNode(t *testing.T, w *world, at time.Time) {
	t.Helper()
	w.mustWrite(graph.Batch{Removes: []graph.Ref{repo("acme/svc")}})
	if _, err := w.node(repo("acme/svc"), nil); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("a removed node now: %v", err)
	}
	if n, err := w.node(repo("acme/svc"), &at); err != nil || !strings.Contains(string(n.Props), "one") {
		t.Fatalf("a removed node as of a time it held: %+v, %v", n, err)
	}
	if _, err := w.node(repo("nobody/knows"), nil); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("an unknown node: %v", err)
	}
}

func (w *world) neighbors(ref graph.Ref, kind string, dir graph.Direction, at *time.Time, limit int) []string {
	w.t.Helper()
	var keys []string
	cursor := ""
	for range 100 {
		var page graph.NeighborPage
		var err error
		w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			page, err = w.g.Neighbors(ctx, tx, w.a, anyone{}, graph.NeighborQuery{Of: ref, Kind: kind, Direction: dir, At: at, After: cursor, Limit: limit})
			return nil
		})
		if err != nil {
			w.t.Fatal(err)
		}
		if len(page.Items) > limit {
			w.t.Fatalf("a page of %d items past its limit %d", len(page.Items), limit)
		}
		for _, n := range page.Items {
			keys = append(keys, n.Node.Key)
		}
		if cursor = page.Next; cursor == "" {
			return keys
		}
	}
	w.t.Fatal("the pages never end")
	return nil
}

func TestNeighborsArePagedByKindAndDirectionNowAndAtATime(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	b := graph.Batch{Nodes: []graph.Node{repoNode("acme/svc", "main")}}
	var want []string
	for i := range 5 {
		key := fmt.Sprintf("sha256:%02d", i)
		want = append(want, key)
		b.Nodes = append(b.Nodes, graph.Node{Ref: image(key), How: graph.Observed})
		b.Edges = append(b.Edges, builds(repo("acme/svc"), image(key), "s"))
	}
	w.mustWrite(b)
	got := w.neighbors(repo("acme/svc"), "notes.builds", graph.Out, nil, 2)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("out of the repository: %v", got)
	}
	if into := w.neighbors(image("sha256:03"), "notes.builds", graph.In, nil, 2); !slices.Equal(into, []string{"acme/svc"}) {
		t.Fatalf("into an image: %v", into)
	}
	if other := w.neighbors(repo("acme/svc"), "notes.runs_in", graph.Out, nil, 2); len(other) != 0 {
		t.Fatalf("another kind: %v", other)
	}
	held, err := w.node(repo("acme/svc"), nil)
	if err != nil {
		t.Fatal(err)
	}
	w.mustWrite(graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.builds", From: repo("acme/svc"), To: image("sha256:02")}}})
	if after := w.neighbors(repo("acme/svc"), "notes.builds", graph.Out, nil, 2); len(after) != 4 || slices.Contains(after, "sha256:02") {
		t.Fatalf("after an end: %v", after)
	}
	// Ported from TestIncrementalPushClosesTheOldEdgeAndAsOfSeesBoth: as of before the end, the ended edge is still there.
	at := held.Begun
	got = w.neighbors(repo("acme/svc"), "notes.builds", graph.Out, &at, 2)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("as of before the end: %v", got)
	}
	if got := w.neighbors(image("sha256:02"), "notes.builds", graph.In, &at, 1); !slices.Equal(got, []string{"acme/svc"}) {
		t.Fatalf("into the image as of before the end: %v", got)
	}
}

// chain writes a line of repositories r00 -> r01 -> ... -> r(n-1) by depends_on.
func (w *world) chain(n int) {
	b := graph.Batch{}
	for i := range n {
		b.Nodes = append(b.Nodes, repoNode(fmt.Sprintf("r%02d", i), "main"))
		if i > 0 {
			b.Edges = append(b.Edges, graph.Edge{Kind: "notes.depends_on", From: repo(fmt.Sprintf("r%02d", i-1)), To: repo(fmt.Sprintf("r%02d", i)), How: graph.Declared})
		}
	}
	w.mustWrite(b)
}

func (w *world) walk(start graph.Ref, dir graph.Direction, budget graph.Budget) graph.Walk {
	w.t.Helper()
	var out graph.Walk
	var err error
	w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		out, err = w.g.Walk(ctx, tx, w.a, anyone{}, graph.WalkQuery{From: start, Kinds: []string{"notes.depends_on"}, Direction: dir, Budget: budget})
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return out
}

// Ported from the original's TestWalkIsBoundedAndSaysSo: a walk stops at its budget of depth or rows and says which, follows a
// cycle without looping, and reports no cut when it saw everything.
func TestAWalkIsBoundedAndSaysWhereItWasCut(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.chain(13)
	checkWalkBudgets(t, w)
	checkWalkCycleAndTime(t, w)
}

// checkWalkBudgets says a walk stops at its depth and row budgets, and at the default depth, and that the walk upstream of the end
// of the chain reaches all of it.
func checkWalkBudgets(t *testing.T, w *world) {
	t.Helper()
	if got := w.walk(repo("r00"), graph.Out, graph.Budget{Depth: 5}); len(got.Reached) != 5 || got.Cut != graph.CutDepth {
		t.Fatalf("depth 5: %d reached, cut %q", len(got.Reached), got.Cut)
	}
	if got := w.walk(repo("r00"), graph.Out, graph.Budget{Rows: 3}); len(got.Reached) != 3 || got.Cut != graph.CutRows {
		t.Fatalf("3 rows: %d reached, cut %q", len(got.Reached), got.Cut)
	}
	got := w.walk(repo("r00"), graph.Out, graph.Budget{})
	if len(got.Reached) != 8 || got.Cut != graph.CutDepth {
		t.Fatalf("the default budget: %d reached, cut %q", len(got.Reached), got.Cut)
	}
	last := got.Reached[7]
	if last.Node.Key != "r08" || last.Depth != 8 || last.Via.From != graph.NodeID(w.a.Organization().ID(), "notes.repository", "r07") {
		t.Fatalf("the last reached: %+v", last)
	}
	if got := w.walk(repo("r12"), graph.In, graph.Budget{Depth: 64}); len(got.Reached) != 12 || got.Cut != graph.CutNone {
		t.Fatalf("upstream of the end: %d reached, cut %q", len(got.Reached), got.Cut)
	}
}

// checkWalkCycleAndTime says a walk around a cycle ends without a cut, a spent time budget says so, and a depth past the setting is
// held to the setting.
func checkWalkCycleAndTime(t *testing.T, w *world) {
	t.Helper()
	w.mustWrite(graph.Batch{Edges: []graph.Edge{{Kind: "notes.depends_on", From: repo("r12"), To: repo("r00"), How: graph.Declared}}})
	if got := w.walk(repo("r00"), graph.Out, graph.Budget{Depth: 64}); len(got.Reached) != 12 || got.Cut != graph.CutNone {
		t.Fatalf("a cycle: %d reached, cut %q", len(got.Reached), got.Cut)
	}
	if got := w.walk(repo("r00"), graph.Out, graph.Budget{Depth: 64, Time: time.Nanosecond}); got.Cut != graph.CutTime {
		t.Fatalf("a budget of time spent: %d reached, cut %q", len(got.Reached), got.Cut)
	}
	if got := w.walk(repo("r12"), graph.Out, graph.Budget{Depth: 1000}); got.Cut != graph.CutNone || len(got.Reached) != 12 {
		t.Fatalf("a depth past the setting is the setting's: %d, %q", len(got.Reached), got.Cut)
	}
}

func (w *world) changes(from, until time.Time, limit int) []graph.Change {
	w.t.Helper()
	var out []graph.Change
	cursor := ""
	for range 100 {
		var page graph.ChangePage
		var err error
		w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error {
			page, err = w.g.Changes(ctx, tx, w.a, anyone{}, graph.ChangeQuery{From: from, Until: until, After: cursor, Limit: limit})
			return nil
		})
		if err != nil {
			w.t.Fatal(err)
		}
		out = append(out, page.Items...)
		if cursor = page.Next; cursor == "" {
			return out
		}
	}
	w.t.Fatal("the pages never end")
	return nil
}

func TestWhatChangedBetweenTwoTimesIsListedInOrderOnce(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.mustWrite(twoNodesAndAnEdge("one"))
	first, err := w.node(repo("acme/svc"), nil)
	if err != nil {
		t.Fatal(err)
	}
	w.mustWrite(twoNodesAndAnEdge("two"))
	w.mustWrite(graph.Batch{Removes: []graph.Ref{image("sha256:aa")}})
	all := w.changes(first.Begun.Add(-time.Second), first.Begun.Add(time.Hour), 1)
	var seen []string
	for _, c := range all {
		what := "node"
		if c.Edge != nil {
			what = "edge"
		}
		side := "ended"
		if c.Began {
			side = "began"
		}
		seen = append(seen, what+" "+side)
	}
	want := []string{"node began", "node began", "edge began", "edge ended", "edge began", "edge ended", "node ended"}
	slices.Sort(seen)
	slices.Sort(want)
	if !slices.Equal(seen, want) {
		t.Fatalf("changes: %v", seen)
	}
	for i := 1; i < len(all); i++ {
		if all[i].At.Before(all[i-1].At) {
			t.Fatalf("out of order at %d: %v then %v", i, all[i-1].At, all[i].At)
		}
	}
	if got := w.changes(first.Begun, first.Begun.Add(time.Hour), 100); len(got) != len(all)-3 {
		t.Fatalf("from the first write's time, exclusive: %d of %d", len(got), len(all))
	}
}

func TestEveryReadAsksThePermissionAndHoldsToItsOrganization(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.mustWrite(twoNodesAndAnEdge("one"))
	now := time.Now()
	// The checks run inside the read, and what they find is reported here, where the test itself fails.
	var problems []string
	fail := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		for name, v := range map[string]graph.Viewer{"denied": nobody{}, "nil": nil} {
			if _, err := w.g.Node(ctx, tx, w.a, v, repo("acme/svc"), nil); !errors.Is(err, graph.ErrDenied) {
				fail("%s: node: %v", name, err)
			}
			if _, err := w.g.Neighbors(ctx, tx, w.a, v, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "notes.builds", Direction: graph.Out}); !errors.Is(err, graph.ErrDenied) {
				fail("%s: neighbors: %v", name, err)
			}
			if _, err := w.g.Walk(ctx, tx, w.a, v, graph.WalkQuery{From: repo("acme/svc"), Kinds: []string{"notes.builds"}, Direction: graph.Out}); !errors.Is(err, graph.ErrDenied) {
				fail("%s: walk: %v", name, err)
			}
			if _, err := w.g.Changes(ctx, tx, w.a, v, graph.ChangeQuery{From: now.Add(-time.Hour), Until: now}); !errors.Is(err, graph.ErrDenied) {
				fail("%s: changes: %v", name, err)
			}
		}
		if _, err := w.g.Node(ctx, tx, w.b, anyone{}, repo("acme/svc"), nil); !errors.Is(err, tenancy.ErrWrongOrganization) {
			fail("another Organization's scope: %v", err)
		}
		if _, err := w.g.Neighbors(ctx, tx, w.a, anyone{}, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "notes.nonsense", Direction: graph.Out}); !errors.Is(err, graph.ErrUndeclared) {
			fail("an undeclared kind: %v", err)
		}
		if _, err := w.g.Neighbors(ctx, tx, w.a, anyone{}, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "notes.builds", Direction: graph.Out, After: "not-a-cursor"}); !errors.Is(err, graph.ErrBadCursor) {
			fail("a forged cursor: %v", err)
		}
		return nil
	})
	for _, p := range problems {
		t.Error(p)
	}
}
