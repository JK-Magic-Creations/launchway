package module_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// graphOf is the graph of a set of modules, made as the server makes it.
func graphOf(t *testing.T, set *module.Set) *graph.Graph {
	t.Helper()
	g, err := set.NewGraph(graph.Settings{})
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
	if !errors.Is(err, module.ErrManifest) {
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
	if want := []string{"notes.note", "other.thing"}; !slices.Equal(holds.To, want) {
		t.Errorf("projects.holds goes to %v, want %v: every kind of resource of every module", holds.To, want)
	}
	if want := []string{"notes.note"}; !slices.Equal(related.To, want) {
		t.Errorf("docs.related goes to %v, want %v: its own and its needs' kinds of resource", related.To, want)
	}
	if want := []string{"projects.project"}; !slices.Equal(holds.From, want) {
		t.Errorf("projects.holds comes from %v, want %v", holds.From, want)
	}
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

// noHooks is a module's hooks on the Projects that hear nothing.
type noHooks struct{}

func (noHooks) Created(context.Context, tenancy.Tx, uuid.UUID, uuid.UUID, string) error { return nil }
func (noHooks) PathsChanged(context.Context, tenancy.Tx, uuid.UUID, []uuid.UUID, []string) error {
	return nil
}
func (noHooks) Deleted(context.Context, tenancy.Tx, uuid.UUID, []uuid.UUID) error { return nil }
func (noHooks) ResourceMoved(context.Context, tenancy.Tx, uuid.UUID, uuid.UUID, string, uuid.UUID, uuid.UUID) error {
	return nil
}

// The set gives the Projects part the hooks the modules declare, each with its module's name, and only those.
func TestTheSetGivesTheProjectsPartTheHooksOfTheModules(t *testing.T) {
	hooked := func(name string) plain {
		return with(name, func(m *module.Manifest) { m.ProjectHooks = noHooks{} })
	}
	set, err := module.Load(hooked("zeta"), named("plain"), hooked("alpha"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, h := range set.ProjectHooks() {
		got = append(got, h.Module)
	}
	if !slices.Equal(got, []string{"alpha", "zeta"}) {
		t.Fatalf("the hooks: %v", got)
	}
}

// A module may read only the shared kinds a kernel part names; a name nobody shares stops the server at load.
func TestAModuleThatReadsAKindNoKernelPartSharesDoesNotLoad(t *testing.T) {
	_, err := module.Load(with("notes", func(m *module.Manifest) { m.GraphReads = []string{"projects.archived_flag"} }))
	if !errors.Is(err, module.ErrManifest) {
		t.Fatalf("a read of a kind nobody shares: %v", err)
	}
	if _, err = module.Load(with("notes", func(m *module.Manifest) { m.GraphReads = []string{"projects.project", "projects.holds"} })); err != nil {
		t.Fatalf("a read of the kinds the Projects part shares: %v", err)
	}
	if err = graph.CheckDecl("notes", graph.Decl{Shared: []graph.Shared{{Kind: "notes.note"}}}); !errors.Is(err, graph.ErrDeclaration) {
		t.Fatalf("a module that shares a kind: %v", err)
	}
}
