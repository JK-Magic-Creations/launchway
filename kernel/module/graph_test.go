package module_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// graphOf is the graph of a set of modules, made as the server makes it.
func graphOf(t *testing.T, set *module.Set) *graph.Graph {
	t.Helper()
	reg, err := set.GraphRegistry(module.KernelGraph())
	if err != nil {
		t.Fatal(err)
	}
	g, err := graph.New(reg, graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func node(name string) graph.NodeKind { return graph.NodeKind{Name: name, Explain: "A kind of node."} }

func edge(name string, from, to string) graph.EdgeKind {
	return graph.EdgeKind{Name: name, Explain: "A kind of edge.", From: []string{from}, To: []string{to}}
}

// Every kind of resource a module declares is also a kind of node of the same name: the register and the graph name one thing.
func TestAResourceKindWithNoNodeKindIsRefusedAtLoad(t *testing.T) {
	_, err := module.Load(with("notes", func(m *module.Manifest) {
		m.Resources = []projects.KindDecl{{Name: "note", Explain: "A note."}}
	}))
	if !errors.Is(err, module.ErrManifest) || !strings.Contains(err.Error(), "notes.note") {
		t.Fatalf("a resource kind with no node kind: %v", err)
	}
	if _, err = module.Load(with("notes", func(m *module.Manifest) {
		m.Resources = []projects.KindDecl{{Name: "note", Explain: "A note."}}
		m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("notes.note")}}
	})); err != nil {
		t.Fatalf("a resource kind with its node kind: %v", err)
	}
}

// What a manifest may say of the graph: names the module's own, properties the catalog allows, every kind explained, and the ends of
// an edge kind only kinds of the module, of a module it needs, or of the kernel.
func TestAModulesGraphKindsAreHeldToItsNamesAndItsNeeds(t *testing.T) {
	notes := with("notes", func(m *module.Manifest) { m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("notes.note")}} })
	cases := map[string][]module.Module{
		"a node kind of another owner": {with("docs", func(m *module.Manifest) { m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("notes.note")}} })},
		"a node kind with no name":     {with("docs", func(m *module.Manifest) { m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.")}} })},
		"a kind twice": {with("docs", func(m *module.Manifest) {
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.a"), node("docs.a")}}
		})},
		"a node kind unexplained": {with("docs", func(m *module.Manifest) { m.Graph = graph.Decl{Nodes: []graph.NodeKind{{Name: "docs.a"}}} })},
		"an edge kind unexplained": {with("docs", func(m *module.Manifest) {
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.a")}, Edges: []graph.EdgeKind{{Name: "docs.b", From: []string{"docs.a"}, To: []string{"docs.a"}}}}
		})},
		"a property with no type": {with("docs", func(m *module.Manifest) {
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{{Name: "docs.a", Explain: "x", Props: []graph.Prop{{Name: "p"}}}}}
		})},
		"an end nobody declares": {with("docs", func(m *module.Manifest) {
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.a")}, Edges: []graph.EdgeKind{edge("docs.b", "docs.a", "docs.zzz")}}
		})},
		"an end of a module not needed": {notes, with("docs", func(m *module.Manifest) {
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.a")}, Edges: []graph.EdgeKind{edge("docs.b", "docs.a", "notes.note")}}
		})},
		"an edge kind with no end": {with("docs", func(m *module.Manifest) {
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.a")}, Edges: []graph.EdgeKind{{Name: "docs.b", Explain: "x"}}}
		})},
		"a resource named but not noded": {with("docs", func(m *module.Manifest) {
			m.Resources = []projects.KindDecl{{Name: "a", Explain: "x"}}
			m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.b")}}
		})},
	}
	for name, mods := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := module.Load(mods...); !errors.Is(err, module.ErrManifest) {
				t.Fatalf("loaded, or refused for another reason: %v", err)
			}
		})
	}
	docs := with("docs", func(m *module.Manifest) {
		m.Needs = []string{"notes"}
		m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("docs.page")}, Edges: []graph.EdgeKind{edge("docs.cites", "docs.page", "notes.note")}}
	})
	if _, err := module.Load(notes, docs); err != nil {
		t.Fatalf("an edge kind to a kind of a module it needs: %v", err)
	}
}

// graph.AnyResource as an end names every kind of resource: the kernel's holds edge reaches those of every module, a module's own
// edge those of itself and the modules it needs.
func TestAnyResourceEndNamesEveryDeclaredResource(t *testing.T) {
	resource := func(m *module.Manifest, name string) {
		m.Resources = []projects.KindDecl{{Name: name, Explain: "A thing."}}
		m.Graph.Nodes = append(m.Graph.Nodes, node(m.Name+"."+name))
	}
	notes := with("notes", func(m *module.Manifest) { resource(m, "note") })
	other := with("other", func(m *module.Manifest) { resource(m, "thing") })
	docs := with("docs", func(m *module.Manifest) {
		m.Needs = []string{"notes"}
		m.Graph.Nodes = []graph.NodeKind{node("docs.page")}
		m.Graph.Edges = []graph.EdgeKind{{Name: "docs.related", Explain: "A page relates to a resource.", From: []string{"docs.page"}, To: []string{graph.AnyResource}}}
	})
	set, err := module.Load(notes, other, docs)
	if err != nil {
		t.Fatal(err)
	}
	reg, err := set.GraphRegistry(module.KernelGraph())
	if err != nil {
		t.Fatal(err)
	}
	// The catalog holds kinds, never the word: a write of the edge to each kind of resource is allowed by the ends it names, and to
	// a kind outside them is not. The ends are read back through the kinds a writer may name.
	g, err := graph.New(reg, graph.Settings{})
	if err != nil {
		t.Fatal(err)
	}
	holds, _ := g.EdgeKind("projects.holds")
	related, _ := g.EdgeKind("docs.related")
	if want := []string{"notes.note", "other.thing"}; !equal(holds.To, want) {
		t.Errorf("projects.holds goes to %v, want %v: every kind of resource of every module", holds.To, want)
	}
	if want := []string{"notes.note"}; !equal(related.To, want) {
		t.Errorf("docs.related goes to %v, want %v: its own and its needs' kinds of resource", related.To, want)
	}
	if want := []string{"projects.project"}; !equal(holds.From, want) {
		t.Errorf("projects.holds comes from %v, want %v", holds.From, want)
	}
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A module that declares kinds of the graph does not start when the kernel gave it no graph; one that declares none starts and has no door.
func TestAModuleIsGivenItsDoorToTheGraphOrDoesNotStart(t *testing.T) {
	with1 := with("notes", func(m *module.Manifest) { m.Graph = graph.Decl{Nodes: []graph.NodeKind{node("notes.note")}} })
	set, err := module.Load(with1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); !errors.Is(err, module.ErrStart) {
		t.Fatalf("started with no graph: %v", err)
	}
	var door *graph.Units
	m := plain{man: with1.man, start: func(_ context.Context, k *module.Kit) error { door = k.Graph(); return nil }}
	if set, err = module.Load(m); err != nil {
		t.Fatal(err)
	}
	d := deps()
	d.Graph = graphOf(t, set)
	if _, err = set.Start(t.Context(), d); err != nil || door == nil {
		t.Fatalf("started with a graph: %v, door %v", err, door)
	}
	none := plain{man: named("plain").man, start: func(_ context.Context, k *module.Kit) error { door = k.Graph(); return nil }}
	if set, err = module.Load(none); err != nil {
		t.Fatal(err)
	}
	door = &graph.Units{}
	if _, err = set.Start(t.Context(), deps()); err != nil || door != nil {
		t.Fatalf("a module with no kinds and no graph: %v, door %v", err, door)
	}
}
