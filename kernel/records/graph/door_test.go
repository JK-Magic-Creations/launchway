package graph_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// testModule is a module of the tests: a manifest and the door to the graph its kit gave it when it started.
type testModule struct {
	man  module.Manifest
	door **graph.Units
}

func (m testModule) Manifest() module.Manifest { return m.man }

func (m testModule) Start(_ context.Context, kit *module.Kit) error {
	*m.door = kit.Graph()
	return nil
}

func moduleKinds(name string) []entry.Spec {
	return []entry.Spec{{Kind: entry.Kind(name + ".changed"), Explain: "The module changed something."}}
}

// The test modules. "ship" owns releases. "notes" needs ship: it owns repositories and images, and says which image shipped in which
// release. "docs" needs notes but not ship: it owns pages and says which page cites which repository. So docs reads notes' kinds and
// not ship's, and notes' own edge to a release is one docs may not follow to its end.
func testModules(doors map[string]**graph.Units) []module.Module {
	str := func(name string, most int) graph.Prop {
		return graph.Prop{Name: name, Type: graph.PropString, Max: most}
	}
	mk := func(name string, needs []string, d graph.Decl) module.Module {
		var door *graph.Units
		doors[name] = &door
		return testModule{man: module.Manifest{Name: name, Explain: "A module of the tests.", Needs: needs, Records: moduleKinds(name), Graph: d}, door: &door}
	}
	return []module.Module{
		mk("ship", nil, graph.Decl{Nodes: []graph.NodeKind{{Name: "ship.release", Explain: "A release.", Props: []graph.Prop{str("name", 20)}}}}),
		mk("notes", []string{"ship"}, graph.Decl{
			Nodes: []graph.NodeKind{
				{Name: "notes.repository", Explain: "A repository.", Props: []graph.Prop{str("branch", 40)}},
				{Name: "notes.image", Explain: "An image by digest."},
			},
			Edges: []graph.EdgeKind{
				{Name: "notes.builds", Explain: "A repository builds an image.", From: []string{"notes.repository"}, To: []string{"notes.image"}},
				{Name: "notes.depends_on", Explain: "A repository depends on another.", From: []string{"notes.repository"}, To: []string{"notes.repository"}},
				{Name: "notes.shipped_in", Explain: "An image shipped in a release.", From: []string{"notes.image"}, To: []string{"ship.release"}},
			},
		}),
		mk("docs", []string{"notes"}, graph.Decl{
			Nodes: []graph.NodeKind{{Name: "docs.page", Explain: "A page."}},
			Edges: []graph.EdgeKind{{Name: "docs.cites", Explain: "A page cites a repository.", From: []string{"docs.page"}, To: []string{"notes.repository"}}},
		}),
	}
}

// doorWorld is two Organizations, the three test modules started as the server starts them, and units of work for each.
type doorWorld struct {
	t     *testing.T
	cell  *admin.Cell
	a, b  tenancy.Scope
	g     *graph.Graph
	doors map[string]*graph.Units
	units map[string]worktest.Units
}

func newDoorWorld(t *testing.T, set graph.Settings) *doorWorld {
	t.Helper()
	return newDoorWorldWith(t, set, wall.Pool{})
}

// newDoorWorldWith is newDoorWorld on a pool of the size given.
func newDoorWorldWith(t *testing.T, set graph.Settings, pool wall.Pool) *doorWorld {
	t.Helper()
	cell, _ := wall.NewCellWith(t, pool)
	w := &doorWorld{t: t, cell: cell, a: wall.NewOrganization(t, cell, "acme"), b: wall.NewOrganization(t, cell, "umbrella"), doors: map[string]*graph.Units{}, units: map[string]worktest.Units{}}
	holders := map[string]**graph.Units{}
	modules, err := module.Load(testModules(holders)...)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := modules.GraphRegistry(module.KernelGraph())
	if err != nil {
		t.Fatal(err)
	}
	if w.g, err = graph.New(reg, set); err != nil {
		t.Fatal(err)
	}
	deps := moduletest.Deps()
	deps.Graph = w.g
	if _, err = modules.Start(t.Context(), deps); err != nil {
		t.Fatal(err)
	}
	kinds := entry.NewRegistry()
	if err = modules.DeclareKinds(kinds); err != nil {
		t.Fatal(err)
	}
	door := recordtest.Memory()
	rec, err := records.New(t.Context(), kinds, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return door.InOrg(ctx, w.a, tenancy.Options{ReadOnly: true}, fn)
	}, entry.WithClock(clock.NewFake(time.Now())))
	if err != nil {
		t.Fatal(err)
	}
	checker := wall.Checker(t, cell)
	for name, h := range holders {
		w.doors[name] = *h
		w.units[name] = worktest.Units{Module: name, Recorder: rec, Checker: checker}
	}
	return w
}

// write runs a unit of the module that writes the batch with the module's own door and records its entry.
func (w *doorWorld) write(module string, scope tenancy.Scope, b graph.Batch) (graph.Result, error) {
	var r graph.Result
	err := w.units[module].Do(w.t.Context(), scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		if r, err = w.doors[module].WriteIn(ctx, u, b); err != nil {
			return err
		}
		return u.Record(ctx, entry.Entry{Kind: entry.Kind(module + ".changed"), Target: entry.Ref{Kind: module + ".repository", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	return r, err
}

func (w *doorWorld) mustWrite(module string, b graph.Batch) {
	w.t.Helper()
	if _, err := w.write(module, w.a, b); err != nil {
		w.t.Fatal(err)
	}
}

// read runs a read-only unit of the module.
func (w *doorWorld) read(module string, scope tenancy.Scope, fn func(ctx context.Context, u *work.Unit, d *graph.Units) error) error {
	return w.units[module].Do(w.t.Context(), scope, true, func(ctx context.Context, u *work.Unit) error { return fn(ctx, u, w.doors[module]) })
}

func repoNodes(keys ...string) []graph.Node {
	var out []graph.Node
	for _, k := range keys {
		out = append(out, graph.Node{Ref: repo(k), Props: map[string]any{"branch": "main"}, How: graph.Observed})
	}
	return out
}

func dependsOn(from, to string) graph.Edge {
	return graph.Edge{Kind: "notes.depends_on", From: repo(from), To: repo(to), How: graph.Observed}
}

// The proof of the whole slice, end to end: three modules that declare kinds in their manifests are started, each writes its own kinds
// in its own unit and reads those of the modules it needs, and what one wrote the next reads, in the same Organization and no other.
func TestModulesDeclareKindsAndWriteAndReadThemInTheirUnitsEndToEnd(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("ship", graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ship.release", Key: "v1"}, Props: map[string]any{"name": "one"}, How: graph.Declared}}})
	w.mustWrite("notes", graph.Batch{
		Nodes: append(repoNodes("acme/svc"), graph.Node{Ref: image("sha256:aa"), How: graph.Observed}),
		Edges: []graph.Edge{{Kind: "notes.builds", From: repo("acme/svc"), To: image("sha256:aa"), How: graph.Observed},
			{Kind: "notes.shipped_in", From: image("sha256:aa"), To: graph.Ref{Kind: "ship.release", Key: "v1"}, How: graph.Observed}},
	})
	w.mustWrite("docs", graph.Batch{
		Nodes: []graph.Node{{Ref: graph.Ref{Kind: "docs.page", Key: "guide"}, How: graph.Declared}},
		Edges: []graph.Edge{{Kind: "docs.cites", From: graph.Ref{Kind: "docs.page", Key: "guide"}, To: repo("acme/svc"), How: graph.Declared}},
	})
	err := w.read("docs", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		n, err := d.NodeIn(ctx, u, repo("acme/svc"), nil)
		if err != nil || n.Writer != "notes" || n.How != graph.Observed || !strings.Contains(string(n.Props), `"branch": "main"`) {
			t.Errorf("docs reads the node notes wrote: %+v, %v", n, err)
		}
		in, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "docs.cites", Direction: graph.In})
		if err != nil || len(in.Items) != 1 || in.Items[0].Node.Key != "guide" {
			t.Errorf("docs reads its own edge: %+v, %v", in, err)
		}
		walk, err := d.WalkIn(ctx, u, graph.WalkQuery{From: repo("acme/svc"), Kinds: []string{"notes.builds"}, Direction: graph.Out})
		if err != nil || len(walk.Reached) != 1 || walk.Reached[0].Node != image("sha256:aa") {
			t.Errorf("docs walks the edge notes wrote: %+v, %v", walk, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A module writes only the kinds its own manifest declares, whatever batch it sends and whichever unit it holds.
func TestAModuleWritesOnlyTheKindsItsManifestDeclares(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("acme/svc")})
	for name, b := range map[string]graph.Batch{
		"another module's node":     {Nodes: []graph.Node{{Ref: graph.Ref{Kind: "docs.page", Key: "p"}, How: graph.Declared}}},
		"another module's edge":     {Edges: []graph.Edge{{Kind: "docs.cites", From: graph.Ref{Kind: "docs.page", Key: "p"}, To: repo("acme/svc"), How: graph.Declared}}},
		"the removal of another's":  {Removes: []graph.Ref{{Kind: "ship.release", Key: "v1"}}},
		"the end of another's edge": {Ends: []graph.EdgeEnd{{Kind: "docs.cites", From: graph.Ref{Kind: "docs.page", Key: "p"}, To: repo("acme/svc")}}},
		"a kind nobody declared":    {Nodes: []graph.Node{{Ref: graph.Ref{Kind: "notes.nothing", Key: "p"}, How: graph.Declared}}},
	} {
		if _, err := w.write("notes", w.a, b); !errors.Is(err, graph.ErrNotYourKind) && !errors.Is(err, graph.ErrUndeclared) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A door is its module's: used in a unit of another module it writes nothing.
	err := w.units["docs"].Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.doors["notes"].WriteIn(ctx, u, graph.Batch{Nodes: repoNodes("acme/other")})
		return err
	})
	if !errors.Is(err, graph.ErrNotYourKind) {
		t.Errorf("notes' door in docs' unit: %v", err)
	}
}

// A module reads its own kinds and those of the modules it needs, and no others.
func TestAModuleReadsOnlyItsOwnKindsAndTheKindsOfItsNeeds(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("ship", graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ship.release", Key: "v1"}, How: graph.Declared}}})
	w.mustWrite("notes", graph.Batch{
		Nodes: append(repoNodes("acme/svc"), graph.Node{Ref: image("sha256:aa"), How: graph.Observed}),
		Edges: []graph.Edge{{Kind: "notes.shipped_in", From: image("sha256:aa"), To: graph.Ref{Kind: "ship.release", Key: "v1"}, How: graph.Observed}},
	})
	w.mustWrite("docs", graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "docs.page", Key: "p"}, How: graph.Declared}},
		Edges: []graph.Edge{{Kind: "docs.cites", From: graph.Ref{Kind: "docs.page", Key: "p"}, To: repo("acme/svc"), How: graph.Declared}}})
	page, release := graph.Ref{Kind: "docs.page", Key: "p"}, graph.Ref{Kind: "ship.release", Key: "v1"}
	err := w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		// notes needs ship, not docs.
		if _, err := d.NodeIn(ctx, u, release, nil); err != nil {
			t.Errorf("notes reads a node of a module it needs: %v", err)
		}
		if _, err := d.NodeIn(ctx, u, page, nil); !errors.Is(err, graph.ErrNotReadable) {
			t.Errorf("notes reads a node of a module it does not need: %v", err)
		}
		if _, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "docs.cites", Direction: graph.In}); !errors.Is(err, graph.ErrNotReadable) {
			t.Errorf("notes reads an edge of a module it does not need: %v", err)
		}
		if _, err := d.WalkIn(ctx, u, graph.WalkQuery{From: repo("acme/svc"), Kinds: []string{"docs.cites"}, Direction: graph.In}); !errors.Is(err, graph.ErrNotReadable) {
			t.Errorf("notes walks an edge of a module it does not need: %v", err)
		}
		if _, err := d.WalkIn(ctx, u, graph.WalkQuery{From: page, Kinds: []string{"notes.builds"}, Direction: graph.Out}); !errors.Is(err, graph.ErrNotReadable) {
			t.Errorf("notes starts a walk at a node of a module it does not need: %v", err)
		}
		if _, err := d.NodeIn(ctx, u, graph.Ref{Kind: "notes.nothing", Key: "x"}, nil); !errors.Is(err, graph.ErrUndeclared) {
			t.Errorf("an undeclared kind: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// docs needs notes, not ship: it follows notes' edge only as far as the kinds it reads.
	err = w.read("docs", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		if _, err := d.NodeIn(ctx, u, release, nil); !errors.Is(err, graph.ErrNotReadable) {
			t.Errorf("docs reads a node of a module it does not need: %v", err)
		}
		q := graph.NeighborQuery{Of: image("sha256:aa"), Kind: "notes.shipped_in", Direction: graph.Out}
		if p, err := d.NeighborsIn(ctx, u, q); err != nil || len(p.Items) != 0 {
			t.Errorf("an edge to a kind docs does not read is left out: %+v, %v", p.Items, err)
		}
		wq := graph.WalkQuery{From: image("sha256:aa"), Kinds: []string{"notes.shipped_in"}, Direction: graph.Out}
		if got, err := d.WalkIn(ctx, u, wq); err != nil || len(got.Reached) != 0 {
			t.Errorf("a walk does not reach a kind docs does not read: %+v, %v", got.Reached, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A door is its module's: notes' door in docs' unit does not read what notes' needs allow.
	err = w.read("docs", w.a, func(ctx context.Context, u *work.Unit, _ *graph.Units) error {
		if _, err := w.doors["notes"].NodeIn(ctx, u, release, nil); !errors.Is(err, graph.ErrNotYourKind) {
			t.Errorf("notes' door in docs' unit reads a release: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	err = w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		q := graph.NeighborQuery{Of: image("sha256:aa"), Kind: "notes.shipped_in", Direction: graph.Out}
		if p, err := d.NeighborsIn(ctx, u, q); err != nil || len(p.Items) != 1 {
			t.Errorf("notes follows its own edge to a kind of a module it needs: %+v, %v", p.Items, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// What one Organization's unit wrote, another's does not read, by the door as by the wall.
func TestAModuleReadIsWalled(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("acme/svc", "acme/lib"), Edges: []graph.Edge{dependsOn("acme/svc", "acme/lib")}})
	if a, b := graph.NodeID(w.a.Organization().ID(), "notes.repository", "acme/svc"), graph.NodeID(w.b.Organization().ID(), "notes.repository", "acme/svc"); a == b {
		t.Fatal("the same key in two Organizations is the same node id")
	}
	err := w.read("notes", w.b, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		if _, err := d.NodeIn(ctx, u, repo("acme/svc"), nil); !errors.Is(err, graph.ErrNotFound) {
			t.Errorf("another Organization's node: %v", err)
		}
		p, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "notes.depends_on", Direction: graph.Out})
		if err != nil || len(p.Items) != 0 {
			t.Errorf("another Organization's edges: %+v, %v", p.Items, err)
		}
		got, err := d.WalkIn(ctx, u, graph.WalkQuery{From: repo("acme/svc"), Kinds: []string{"notes.depends_on"}, Direction: graph.Out})
		if err != nil || len(got.Reached) != 0 {
			t.Errorf("a walk in another Organization: %+v, %v", got.Reached, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Written in b, the same key is its own node, and a's is unchanged.
	if _, err = w.write("notes", w.b, graph.Batch{Nodes: repoNodes("acme/svc")}); err != nil {
		t.Fatal(err)
	}
	err = w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		p, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("acme/svc"), Kind: "notes.depends_on", Direction: graph.Out})
		if err != nil || len(p.Items) != 1 {
			t.Errorf("a's edge after b wrote the same key: %+v, %v", p.Items, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// An edge that stops holding is closed, never deleted: what held before is still read at the time, and not now.
func TestAnEdgeThatDisappearsIsClosedNeverDeleted(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("a", "b"), Edges: []graph.Edge{dependsOn("a", "b")}})
	before := time.Now()
	time.Sleep(20 * time.Millisecond)
	w.mustWrite("notes", graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.depends_on", From: repo("a"), To: repo("b")}}})
	err := w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		q := graph.NeighborQuery{Of: repo("a"), Kind: "notes.depends_on", Direction: graph.Out}
		now, err := d.NeighborsIn(ctx, u, q)
		if err != nil || len(now.Items) != 0 {
			t.Errorf("the closed edge still holds: %+v, %v", now.Items, err)
		}
		q.At = &before
		then, err := d.NeighborsIn(ctx, u, q)
		if err != nil || len(then.Items) != 1 || then.Items[0].Edge.Ended == nil || then.Items[0].Edge.EndedBy == "" {
			t.Errorf("the closed edge is gone from history: %+v, %v", then.Items, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Seen again, it begins again: a second span, the first kept.
	w.mustWrite("notes", graph.Batch{Edges: []graph.Edge{dependsOn("a", "b")}})
	err = w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		now, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("a"), Kind: "notes.depends_on", Direction: graph.Out})
		if err != nil || len(now.Items) != 1 || now.Items[0].Edge.Ended != nil {
			t.Errorf("the edge seen again: %+v, %v", now.Items, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The write is in the transaction of the module's own change: it commits with it and goes with it.
func TestAGraphWriteIsInTheTransactionOfTheModulesChange(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	boom := errors.New("the module's own change failed")
	err := w.units["notes"].Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.doors["notes"].WriteIn(ctx, u, graph.Batch{Nodes: repoNodes("a")}); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	err = w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		if _, err := d.NodeIn(ctx, u, repo("a"), nil); !errors.Is(err, graph.ErrNotFound) {
			t.Errorf("a node written in a unit that failed: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A write and a read in one unit: the read sees what the unit wrote, before either commits.
	err = w.units["notes"].Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.doors["notes"].WriteIn(ctx, u, graph.Batch{Nodes: repoNodes("a")}); err != nil {
			return err
		}
		if _, err := w.doors["notes"].NodeIn(ctx, u, repo("a"), nil); err != nil {
			t.Errorf("a unit does not read its own write: %v", err)
		}
		return u.Record(ctx, entry.Entry{Kind: "notes.changed", Target: entry.Ref{Kind: "notes.repository", ID: uuid.New()}, Outcome: entry.Succeeded})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The door is for a unit of work: none, an ended one and a read-only one write nothing; the reads need a live unit of the module.
func TestTheDoorRefusesOutsideAUnit(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	d := w.doors["notes"]
	if _, err := d.WriteIn(t.Context(), nil, graph.Batch{Nodes: repoNodes("a")}); !errors.Is(err, work.ErrUnitEnded) {
		t.Errorf("no unit: %v", err)
	}
	if _, err := d.NodeIn(t.Context(), nil, repo("a"), nil); !errors.Is(err, work.ErrUnitEnded) {
		t.Errorf("no unit, a read: %v", err)
	}
	var kept *work.Unit
	if err := w.units["notes"].Do(t.Context(), w.a, true, func(_ context.Context, u *work.Unit) error {
		kept = u
		_, err := d.WriteIn(t.Context(), u, graph.Batch{Nodes: repoNodes("a")})
		if !errors.Is(err, graph.ErrReadOnly) {
			t.Errorf("a read-only unit: %v", err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WriteIn(t.Context(), kept, graph.Batch{Nodes: repoNodes("a")}); !errors.Is(err, work.ErrUnitEnded) {
		t.Errorf("an ended unit: %v", err)
	}
	var none *graph.Units
	if _, err := none.WriteIn(t.Context(), kept, graph.Batch{}); !errors.Is(err, graph.ErrNotReady) {
		t.Errorf("no door: %v", err)
	}
	if _, err := (*graph.Graph)(nil).UnitsFor("notes", nil).NodeIn(t.Context(), kept, repo("a"), nil); !errors.Is(err, graph.ErrNotReady) {
		t.Errorf("a door on no graph: %v", err)
	}
}

// The limits of the door, each held: the items of a write, the bytes of a key, the bytes and the names of the properties, the page of
// a read, and the depth and the rows of a walk, whatever the module asks for.
func TestTheLimitsOfTheDoorHold(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{MaxBatch: 5, MaxKeyBytes: 12, MaxPropsBytes: 48, MaxStringBytes: 30, Page: 2, MaxPage: 3, WalkDepth: 3, MaxWalkDepth: 4, WalkRows: 5, MaxWalkRows: 6})
	var many []graph.Node
	for i := range 6 {
		many = append(many, graph.Node{Ref: repo(fmt.Sprintf("r%d", i)), How: graph.Observed})
	}
	if _, err := w.write("notes", w.a, graph.Batch{Nodes: many}); !errors.Is(err, graph.ErrTooLarge) {
		t.Errorf("more than the batch: %v", err)
	}
	if _, err := w.write("notes", w.a, graph.Batch{Nodes: []graph.Node{{Ref: repo("a-key-of-thirteen"), How: graph.Observed}}}); !errors.Is(err, graph.ErrBadWrite) {
		t.Errorf("a long key: %v", err)
	}
	release := func(name string) graph.Batch {
		return graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "ship.release", Key: "v1"}, How: graph.Declared, Props: map[string]any{"name": name}}}}
	}
	if _, err := w.write("ship", w.a, release(strings.Repeat("x", 21))); !errors.Is(err, graph.ErrBadWrite) {
		t.Errorf("a string longer than its property says: %v", err)
	}
	if _, err := w.write("ship", w.a, release(strings.Repeat("x", 20))); err != nil {
		t.Errorf("a string as long as its property says: %v", err)
	}
	if _, err := w.write("notes", w.a, graph.Batch{Nodes: []graph.Node{{Ref: repo("a"), How: graph.Observed, Props: map[string]any{"branch": strings.Repeat("x", 40)}}}}); !errors.Is(err, graph.ErrBadWrite) {
		t.Errorf("properties of more bytes than the setting: %v", err)
	}
	if _, err := w.write("notes", w.a, graph.Batch{Nodes: []graph.Node{{Ref: repo("a"), How: graph.Observed, Props: map[string]any{"colour": "red"}}}}); !errors.Is(err, graph.ErrBadWrite) {
		t.Errorf("a property the kind does not declare: %v", err)
	}
	if _, err := w.write("notes", w.a, graph.Batch{Nodes: []graph.Node{{Ref: repo("a"), How: graph.AI}}}); !errors.Is(err, graph.ErrReserved) {
		t.Errorf("a derivation by a model: %v", err)
	}
	for _, nodes := range [][]string{{"c0", "c1", "c2", "c3", "c4"}, {"c5", "c6"}} {
		w.mustWrite("notes", graph.Batch{Nodes: repoNodes(nodes...)})
	}
	for i := 1; i < 7; i++ {
		w.mustWrite("notes", graph.Batch{Edges: []graph.Edge{dependsOn(fmt.Sprintf("c%d", i-1), fmt.Sprintf("c%d", i))}})
	}
	var fan graph.Batch
	for i := range 4 {
		fan.Nodes = append(fan.Nodes, graph.Node{Ref: repo(fmt.Sprintf("f%d", i)), How: graph.Observed})
		fan.Edges = append(fan.Edges, dependsOn("c0", fmt.Sprintf("f%d", i)))
	}
	w.mustWrite("notes", graph.Batch{Nodes: fan.Nodes})
	w.mustWrite("notes", graph.Batch{Edges: fan.Edges})
	err := w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		q := graph.NeighborQuery{Of: repo("c0"), Kind: "notes.depends_on", Direction: graph.Out}
		if p, err := d.NeighborsIn(ctx, u, q); err != nil || len(p.Items) != 2 || p.Next == "" {
			t.Errorf("a page that asks for none is the default: %d items, next %q, %v", len(p.Items), p.Next, err)
		}
		q.Limit = 1000
		if p, err := d.NeighborsIn(ctx, u, q); err != nil || len(p.Items) != 3 || p.Next == "" {
			t.Errorf("a page that asks for more is the most: %d items, next %q, %v", len(p.Items), p.Next, err)
		}
		wq := graph.WalkQuery{From: repo("c0"), Kinds: []string{"notes.depends_on"}, Direction: graph.Out, Budget: graph.Budget{Depth: 1000, Rows: 1000}}
		got, err := d.WalkIn(ctx, u, wq)
		if err != nil || got.Cut != graph.CutRows || len(got.Reached) != 6 {
			t.Errorf("a walk that asks for more rows than the most: cut %q, %d reached, %v", got.Cut, len(got.Reached), err)
		}
		wq = graph.WalkQuery{From: repo("c0"), Kinds: []string{"notes.depends_on"}, Direction: graph.Out, Budget: graph.Budget{Depth: 1000, Rows: 1000}}
		if got, err = d.WalkIn(ctx, u, graph.WalkQuery{From: repo("c1"), Kinds: wq.Kinds, Direction: graph.Out, Budget: wq.Budget}); err != nil || got.Cut != graph.CutDepth || len(got.Reached) != 4 {
			t.Errorf("a walk that asks for more depth than the most: cut %q, %d reached, %v", got.Cut, len(got.Reached), err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A read in a unit holds the planner to indexes for its statements only: the module's own statements that follow run as before.
func TestAReadGivesTheUnitsPlannerSettingsBack(t *testing.T) {
	w := newDoorWorld(t, graph.Settings{})
	w.mustWrite("notes", graph.Batch{Nodes: repoNodes("a")})
	err := w.read("notes", w.a, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		setting := func() string {
			var v string
			if err := u.Tx().QueryRow(ctx, "SELECT current_setting('enable_seqscan') || '/' || current_setting('statement_timeout')").Scan(&v); err != nil {
				t.Fatal(err)
			}
			return v
		}
		before := setting()
		if _, err := d.NodeIn(ctx, u, repo("a"), nil); err != nil {
			return err
		}
		if _, err := d.NodeIn(ctx, u, repo("missing"), nil); !errors.Is(err, graph.ErrNotFound) {
			t.Errorf("a missing node: %v", err)
		}
		if after := setting(); after != before {
			t.Errorf("after a read the unit's planner is %s, was %s", after, before)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// What modules wrote through their doors goes with the Organization, and another Organization's graph stays whole.
func TestWhatModulesWroteThroughTheirDoorsIsErasedWithTheirOrganization(t *testing.T) {
	w := newDoorWorldWith(t, graph.Settings{}, wall.Pool{Erase: true})
	for _, scope := range []tenancy.Scope{w.a, w.b} {
		if _, err := w.write("notes", scope, graph.Batch{Nodes: repoNodes("a", "b"), Edges: []graph.Edge{dependsOn("a", "b")}}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.write("docs", scope, graph.Batch{Nodes: []graph.Node{{Ref: graph.Ref{Kind: "docs.page", Key: "p"}, How: graph.Declared}},
			Edges: []graph.Edge{{Kind: "docs.cites", From: graph.Ref{Kind: "docs.page", Key: "p"}, To: repo("a"), How: graph.Declared}}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.write("notes", w.a, graph.Batch{Ends: []graph.EdgeEnd{{Kind: "notes.depends_on", From: repo("a"), To: repo("b")}}}); err != nil {
		t.Fatal(err)
	}
	org := w.a.Organization().ID()
	if _, err := w.cell.BeginDeletion(t.Context(), org); err != nil {
		t.Fatal(err)
	}
	for done, batches := false, 0; !done; batches++ {
		if batches > 100 {
			t.Fatal("the sweep did not finish")
		}
		var err error
		if done, err = wall.SweepBatches(t.Context(), w.cell, org, 1); err != nil {
			t.Fatal(err)
		}
	}
	err := w.read("docs", w.b, func(ctx context.Context, u *work.Unit, d *graph.Units) error {
		p, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("a"), Kind: "docs.cites", Direction: graph.In})
		if err != nil || len(p.Items) != 1 {
			t.Errorf("the other Organization's page after the deletion: %+v, %v", p.Items, err)
		}
		q, err := d.NeighborsIn(ctx, u, graph.NeighborQuery{Of: repo("a"), Kind: "notes.depends_on", Direction: graph.Out})
		if err != nil || len(q.Items) != 1 {
			t.Errorf("the other Organization's edge after the deletion: %+v, %v", q.Items, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
