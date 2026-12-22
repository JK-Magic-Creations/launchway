package graph_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func pkg(key string) graph.Ref { return graph.Ref{Kind: "notes.package", Key: key} }

func manifests(of string) graph.EvidenceScope {
	return graph.EvidenceScope{Source: "notes.manifests", About: repo(of)}
}

// uses is what a repository's manifest says of the packages: each is a node and an edge to it.
func uses(of, file string, packages ...string) []graph.Evidence {
	var out []graph.Evidence
	for _, p := range packages {
		out = append(out, graph.Evidence{Node: pkg(p), File: file, How: graph.Observed, Props: map[string]any{"license": of}},
			graph.Evidence{Edge: &graph.EdgeEnd{Kind: "notes.uses", From: repo(of), To: pkg(p)}, File: file, How: graph.Declared})
	}
	return out
}

// speak runs one unit of the notes module that does what is given with the module's graph, and records its entry.
func (w *world) speak(scope tenancy.Scope, do func(ctx context.Context, u *graph.Units, unit *work.Unit) error) error {
	return w.units.Do(w.t.Context(), scope, false, func(ctx context.Context, unit *work.Unit) error {
		if err := do(ctx, w.g.UnitsFor("notes", nil, nil), unit); err != nil {
			return err
		}
		return unit.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.repository", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
}

func (w *world) page(scope tenancy.Scope, p graph.EvidencePage) (out graph.EvidenceResult, err error) {
	err = w.speak(scope, func(ctx context.Context, u *graph.Units, unit *work.Unit) (err error) {
		out, err = u.SayIn(ctx, unit, p)
		return err
	})
	return out, err
}

// say says a whole scope as one run, in pages of at most size, and answers what changed in the graph.
func (w *world) say(scope tenancy.Scope, s graph.EvidenceScope, run int64, size int, items []graph.Evidence) (graph.Result, error) {
	var total graph.Result
	if err := w.speak(scope, func(_ context.Context, u *graph.Units, unit *work.Unit) error { return u.SortEvidence(unit, items) }); err != nil {
		return total, err
	}
	var cursor graph.EvidenceCursor
	for {
		n := min(size, len(items))
		r, err := w.page(scope, graph.EvidencePage{Scope: s, Run: run, Commit: fmt.Sprint("c", run), Total: len(items), After: cursor, Items: items[:n], Last: n == len(items)})
		if err != nil {
			return total, err
		}
		total.NodesBegun, total.NodesEnded = total.NodesBegun+r.Graph.NodesBegun, total.NodesEnded+r.Graph.NodesEnded
		total.EdgesBegun, total.EdgesEnded = total.EdgesBegun+r.Graph.EdgesBegun, total.EdgesEnded+r.Graph.EdgesEnded
		total.EdgesAtLimit += r.Graph.EdgesAtLimit
		if r.Done {
			return total, nil
		}
		items, cursor = items[r.Taken:], r.Next
	}
}

func (w *world) mustSay(of string, run int64, size int, items []graph.Evidence) graph.Result {
	w.t.Helper()
	r, err := w.say(w.a, manifests(of), run, size, items)
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *world) drop(scope tenancy.Scope, s graph.EvidenceScope) error {
	for more := true; more; {
		if err := w.speak(scope, func(ctx context.Context, u *graph.Units, unit *work.Unit) (err error) {
			_, more, err = u.DropIn(ctx, unit, s)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// holding are the keys of the nodes of packages that hold, and the edges to them that do.
func (w *world) holding(scope tenancy.Scope) (nodes, edges int) {
	w.t.Helper()
	for _, s := range w.spans(scope, false) {
		if s.kind == "notes.package" && s.holds() {
			nodes++
		}
	}
	for _, s := range w.spans(scope, true) {
		if s.kind == "notes.uses" && s.holds() {
			edges++
		}
	}
	return nodes, edges
}

func (w *world) wantHolding(nodes, edges int) {
	w.t.Helper()
	if n, e := w.holding(w.a); n != nodes || e != edges {
		w.t.Fatalf("%d packages and %d uses hold, want %d and %d", n, e, nodes, edges)
	}
}

func (w *world) repos(names ...string) {
	w.t.Helper()
	for _, scope := range []tenancy.Scope{w.a, w.b} {
		var b graph.Batch
		for _, n := range names {
			b.Nodes = append(b.Nodes, graph.Node{Ref: repo(n), How: graph.Observed})
		}
		if _, err := w.write(scope, b); err != nil && scope == w.a {
			w.t.Fatal(err)
		}
	}
}

// A node or an edge holds while any source says it: two that say the same package never take it from each other, and it ends with
// the last. A node says nothing a source added.
func TestASharedNodeHoldsWhileAnySourceSaysIt(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one", "two")
	first := w.mustSay("one", 1, 100, uses("one", "go.mod", "a", "b"))
	second := w.mustSay("two", 1, 100, uses("two", "go.mod", "b"))
	if first.NodesBegun != 2 || first.EdgesBegun != 2 || second.NodesBegun != 0 || second.EdgesBegun != 1 {
		t.Fatalf("first %+v, second %+v", first, second)
	}
	for _, s := range w.spans(w.a, false) {
		if s.kind == "notes.package" && s.props != "{}" {
			t.Fatalf("a shared node holds what a source said: %s", s.props)
		}
	}
	w.wantHolding(2, 3)
	if r := w.mustSay("one", 2, 100, uses("one", "go.mod", "a")); r.NodesEnded != 0 || r.EdgesEnded != 1 {
		t.Fatalf("one stops using b: %+v", r)
	}
	w.wantHolding(2, 2)
	if err := w.drop(w.a, manifests("two")); err != nil {
		t.Fatal(err)
	}
	w.wantHolding(1, 1)
	if err := w.drop(w.a, manifests("one")); err != nil {
		t.Fatal(err)
	}
	w.wantHolding(0, 0)
}

// An unchanged scan writes no evidence, no count and no span, and a second file that says the same thing changes no span.
func TestAnUnchangedScanWritesNothing(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	items := uses("one", "go.mod", "a", "b", "c")
	w.mustSay("one", 1, 4, items)
	watch := testlib.Watch(t, w.url)
	tables := []string{"graph_evidence", "graph_subjects", "graph_nodes", "graph_edges"}
	versions := func() string {
		var out []string
		for _, table := range tables {
			out = append(out, watch.RowVersions(t.Context(), "kernel", table))
		}
		return strings.Join(out, "\n")
	}
	before := versions()
	if r := w.mustSay("one", 2, 4, items); r.Changed() {
		t.Fatalf("an unchanged scan changed %+v", r)
	}
	if after := versions(); after != before {
		t.Fatalf("an unchanged scan wrote rows:\n%s\nwas\n%s", after, before)
	}
	if r := w.mustSay("one", 3, 100, append(uses("one", "go.mod", "a", "b", "c"), uses("one", "tools/go.mod", "a")...)); r.Changed() {
		t.Fatalf("a second file changed %+v", r)
	}
}

// A run goes through its scope in pages of bounded size, and takes away what it no longer finds, also when that is more than a page
// holds; a page said again changes nothing.
func TestARunIsSaidInBoundedPages(t *testing.T) {
	w := newWorld(t, graph.Settings{MaxBatch: 4})
	w.repos("one")
	var names []string
	for i := range 15 {
		names = append(names, fmt.Sprint("p", i))
	}
	if r := w.mustSay("one", 1, 4, uses("one", "go.mod", names...)); r.NodesBegun != 15 || r.EdgesBegun != 15 {
		t.Fatalf("%+v", r)
	}
	w.wantHolding(15, 15)
	if r := w.mustSay("one", 2, 4, uses("one", "go.mod", "p3")); r.NodesEnded != 14 || r.EdgesEnded != 14 {
		t.Fatalf("all but one: %+v", r)
	}
	w.wantHolding(1, 1)
	w.mustSay("one", 3, 4, nil)
	w.wantHolding(0, 0)
}

// A run older than the newest seen changes nothing, whether it starts late or goes on after the newer one began; the same run may
// be said again.
func TestAnOlderRunNeverReplacesANewerOne(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	old := uses("one", "go.mod", "a", "b")
	if err := w.speak(w.a, func(_ context.Context, u *graph.Units, unit *work.Unit) error { return u.SortEvidence(unit, old) }); err != nil {
		t.Fatal(err)
	}
	started, err := w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 4, Commit: "c4", Total: len(old), Items: old[:1]})
	if err != nil || started.Done {
		t.Fatalf("%+v %v", started, err)
	}
	w.mustSay("one", 5, 100, uses("one", "go.mod", "c"))
	for name, p := range map[string]graph.EvidencePage{
		"the older run goes on":               {Scope: manifests("one"), Run: 4, Commit: "c4", After: started.Next, Items: old[1:], Last: true},
		"a run for an older push starts late": {Scope: manifests("one"), Run: 3, Commit: "c3", Total: len(old), Items: old, Last: true},
		"the same number with another commit": {Scope: manifests("one"), Run: 5, Commit: "other", Total: len(old), Items: old, Last: true},
	} {
		if _, err = w.page(w.a, p); !errors.Is(err, graph.ErrStaleRun) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.wantHolding(1, 1)
	// A page said again does not take the run back: the run goes on from where it had come to.
	more := uses("one", "go.mod", "c", "d")
	if err = w.speak(w.a, func(_ context.Context, u *graph.Units, unit *work.Unit) error { return u.SortEvidence(unit, more) }); err != nil {
		t.Fatal(err)
	}
	first := graph.EvidencePage{Scope: manifests("one"), Run: 6, Commit: "c6", Total: len(more), Items: more[:1]}
	one, err := w.page(w.a, first)
	if err != nil {
		t.Fatal(err)
	}
	two, err := w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 6, Commit: "c6", After: one.Next, Items: more[1:3]})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 6, Commit: "c6", After: one.Next, Items: more[1:2]}); err != nil {
		t.Fatal(err)
	}
	if _, err = w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 6, Commit: "c6", After: two.Next, Items: more[3:], Last: true}); err != nil {
		t.Fatal(err)
	}
	// The last page said again, when its answer was lost, is taken and changes nothing.
	if again, err := w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 6, Commit: "c6", After: two.Next, Items: more[3:], Last: true}); err != nil || !again.Done || again.Graph.Changed() {
		t.Fatalf("the last page again: %+v %v", again, err)
	}
	w.wantHolding(2, 2)
	w.mustSay("one", 7, 100, uses("one", "go.mod", "c"))
	if r := w.mustSay("one", 7, 100, uses("one", "go.mod", "c")); r.Changed() {
		t.Fatalf("the same run again: %+v", r)
	}
}

// A run that fails or is refused leaves what the last finished run said, and the scope says so.
func TestAFailedRunKeepsTheLastState(t *testing.T) {
	w := newWorld(t, graph.Settings{MaxScopeRows: 4})
	w.repos("one")
	w.mustSay("one", 1, 100, uses("one", "go.mod", "a"))
	_, err := w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 2, Commit: "c2", Total: 5})
	if !errors.Is(err, graph.ErrScopeFull) {
		t.Fatalf("a run too large: %v", err)
	}
	if err = w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error {
		return u.FailIn(ctx, unit, manifests("one"), 2, "c2", "too many manifests")
	}); err != nil {
		t.Fatal(err)
	}
	var state graph.EvidenceState
	if err = w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) (err error) {
		state, err = u.EvidenceIn(ctx, unit, manifests("one"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if state.Commit != "c1" || state.Failed != "c2" || state.Failure != "too many manifests" || state.Updating != "" || state.Rows != 2 || state.At == nil {
		t.Fatalf("%+v", state)
	}
	w.wantHolding(1, 1)
}

// A dropped scope takes nothing until it is reopened, and another Organization's scope of the same name is its own.
func TestADroppedScopeTakesNothingUntilItIsReopened(t *testing.T) {
	w := newWorld(t, graph.Settings{MaxBatch: 3})
	w.repos("one")
	w.mustSay("one", 7, 3, uses("one", "go.mod", "a", "b", "c", "d"))
	if err := w.drop(w.b, manifests("one")); err != nil {
		t.Fatal(err)
	}
	w.wantHolding(4, 4)
	if err := w.drop(w.a, manifests("one")); err != nil {
		t.Fatal(err)
	}
	w.wantHolding(0, 0)
	if _, err := w.say(w.a, manifests("one"), 8, 3, uses("one", "go.mod", "a")); !errors.Is(err, graph.ErrScopeClosed) {
		t.Fatalf("a dropped scope: %v", err)
	}
	if err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error {
		return u.ReopenIn(ctx, unit, manifests("one"))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.say(w.a, manifests("one"), 6, 3, nil); !errors.Is(err, graph.ErrStaleRun) {
		t.Fatalf("a run older than the one before the drop: %v", err)
	}
	w.mustSay("one", 7, 3, uses("one", "go.mod", "a"))
	w.wantHolding(1, 1)
}

// What holds by evidence is not written directly, a scope that says an edge says its ends, and a source is its writer's.
func TestEvidenceIsHeldToItsRules(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	if _, err := w.write(w.a, graph.Batch{Nodes: []graph.Node{{Ref: pkg("a"), How: graph.Observed}}}); !errors.Is(err, graph.ErrEvidenced) {
		t.Errorf("a direct write: %v", err)
	}
	edge := uses("one", "go.mod", "a")[1:]
	if _, err := w.say(w.a, manifests("one"), 1, 100, edge); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("an edge whose end the scope does not say: %v", err)
	}
	// A later run that keeps an edge and no longer says its end is refused, and nothing of the page is kept.
	w.mustSay("one", 1, 100, uses("one", "go.mod", "a"))
	if _, err := w.say(w.a, manifests("one"), 2, 100, edge); !errors.Is(err, graph.ErrNoNode) {
		t.Errorf("an edge kept without its end: %v", err)
	}
	w.wantHolding(1, 1)
	bad := []graph.Evidence{{Node: repo("one"), How: graph.Observed}}
	if _, err := w.say(w.a, manifests("one"), 1, 100, bad); !errors.Is(err, graph.ErrEvidenced) {
		t.Errorf("evidence of a kind written directly: %v", err)
	}
	theirs := graph.EvidenceScope{Source: "core.manifests", About: repo("one")}
	if _, err := w.say(w.a, theirs, 1, 100, nil); !errors.Is(err, graph.ErrBadWrite) {
		t.Errorf("another owner's source: %v", err)
	}
}

// Many scans side by side that say and then drop the same packages all succeed, run again when they meet, and leave nothing.
func TestManyScansSideBySideOnSharedNodes(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	const scans = 8
	var names, shared []string
	for i := range scans {
		names = append(names, fmt.Sprint("r", i))
	}
	for i := range 200 {
		shared = append(shared, fmt.Sprint("p", i))
	}
	w.repos(names...)
	side := func(what func(name string) error) {
		t.Helper()
		done := make(chan error, scans)
		for _, name := range names {
			go func() {
				var err error
				for range 20 {
					if err = what(name); !tenancy.IsConflicting(err) {
						break
					}
				}
				done <- err
			}()
		}
		for range scans {
			if err := <-done; err != nil {
				t.Fatal(err)
			}
		}
	}
	side(func(name string) error {
		_, err := w.say(w.a, manifests(name), 1, 100, uses(name, "go.mod", shared...))
		return err
	})
	if n, e := w.holding(w.a); n != 200 || e != 200*scans {
		t.Fatalf("%d packages and %d uses hold", n, e)
	}
	side(func(name string) error { return w.drop(w.a, manifests(name)) })
	if n, e := w.holding(w.a); n != 0 || e != 0 {
		t.Errorf("%d packages and %d uses still hold", n, e)
	}
}

// A node written directly is not removed while the remover's own evidence speaks of it: a scope about it, or an edge of it that any
// of its scopes says. Once those are dropped it goes, and nothing of it is left holding.
func TestANodeThatEvidenceSpeaksOfIsNotRemoved(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one", "two")
	remove := func(name string) error {
		_, err := w.write(w.a, graph.Batch{Removes: []graph.Ref{repo(name)}})
		return err
	}
	w.mustSay("one", 1, 100, uses("two", "go.mod", "a")) // the scope is about one, its edge is two's
	for _, name := range []string{"one", "two"} {
		if err := remove(name); !errors.Is(err, graph.ErrStillHeld) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.wantHolding(1, 1)
	if err := w.drop(w.a, manifests("one")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		if err := remove(name); err != nil {
			t.Errorf("%s after the drop: %v", name, err)
		}
	}
	w.wantHolding(0, 0)
}

// A node that ends in the middle of a run and is said again by another scope takes no edge from the first: what evidence says is not
// ended when its end is begun again.
func TestANodeBegunAgainKeepsTheEdgesEvidenceSays(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one", "two")
	w.mustSay("one", 1, 100, uses("one", "go.mod", "a"))
	// Run 2 of one says no node: its first page takes the node away, and the run stops before it comes to the edges.
	next := uses("one", "go.mod", "b")
	if err := w.speak(w.a, func(_ context.Context, u *graph.Units, unit *work.Unit) error { return u.SortEvidence(unit, next) }); err != nil {
		t.Fatal(err)
	}
	if _, err := w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 2, Commit: "c2", Total: len(next), Items: next[:1]}); err != nil {
		t.Fatal(err)
	}
	w.mustSay("two", 1, 100, uses("two", "go.mod", "a"))
	held := 0
	for _, s := range w.spans(w.a, true) {
		if s.kind == "notes.uses" && s.holds() && s.from == graph.NodeID(w.a.Organization().ID(), "notes.repository", "one") &&
			s.to == graph.NodeID(w.a.Organization().ID(), "notes.package", "a") {
			held++
		}
	}
	if held != 1 {
		t.Errorf("one's use of a holds %d times", held)
	}
}
