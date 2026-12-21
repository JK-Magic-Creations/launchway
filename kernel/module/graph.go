package module

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
)

// The declaration types a manifest names its kinds of the software graph with: a module reaches them here, never in the graph's own
// package. They are the graph's types, not copies of them, so a manifest is checked and stored as the graph holds it.
type (
	// GraphDecl is what a module declares of the software graph: its kinds of node and of edge.
	GraphDecl = graph.Decl
	// GraphNodeKind is a kind of node: its name (the module's name, a dot and a word), what it is and its properties.
	GraphNodeKind = graph.NodeKind
	// GraphEdgeKind is a kind of directed edge: the kinds it may join, and its properties.
	GraphEdgeKind = graph.EdgeKind
	// GraphProp is a property of a kind.
	GraphProp = graph.Prop
	// GraphPropType is the type of a property.
	GraphPropType = graph.PropType
)

// The types of a property of a kind of the graph, and the end of an edge that stands for every kind of resource.
const (
	GraphString GraphPropType = graph.PropString
	GraphInt    GraphPropType = graph.PropInt
	GraphBool   GraphPropType = graph.PropBool
	GraphTime   GraphPropType = graph.PropTime
	// GraphAnyResource as an end of an edge kind stands for every kind of resource of the module and the modules it needs.
	GraphAnyResource = graph.AnyResource
)

// Graph is the module's door to the software graph: in its unit of work it upserts and retires nodes and edges of the kinds it
// declared (Manifest.Graph), and reads those and the kinds of the modules it needs, walled to the unit's Organization. It is nil when the
// server gave no graph.
func (k *Kit) Graph() *graph.Units { return k.graph }

// checkGraph holds a module's declaration of graph kinds to what one module can say alone: its names and properties, an
// explanation of each kind, and that each kind of resource it declares is also a kind of node of that name.
func checkGraph(m Manifest) error {
	if err := graph.CheckDecl(m.Name, m.Graph); err != nil {
		return fmt.Errorf("its graph kinds: %w", err)
	}
	shared := map[string]bool{}
	for _, d := range KernelGraph() {
		for _, sh := range d.Shared {
			shared[sh.Kind] = true
		}
	}
	for _, r := range m.GraphReads {
		if !shared[r] {
			return fmt.Errorf("it reads graph kind %s, which no kernel part shares", r)
		}
	}
	nodes := map[string]bool{}
	for _, n := range m.Graph.Nodes {
		if strings.TrimSpace(n.Explain) == "" {
			return fmt.Errorf("the graph node kind %s says nothing of what it is", n.Name)
		}
		nodes[n.Name] = true
	}
	for _, e := range m.Graph.Edges {
		if strings.TrimSpace(e.Explain) == "" {
			return fmt.Errorf("the graph edge kind %s says nothing of what it means", e.Name)
		}
	}
	for _, r := range m.Resources {
		if full := projects.FullKind(m.Name, r.Name); !nodes[full] {
			return fmt.Errorf("the kind of resource %s is not declared as a graph node kind of that name", full)
		}
	}
	return nil
}

// checkGraphEnds holds each edge kind of every module to name, at its ends, only kinds of node of the module, of the modules it
// needs, or of a kernel part: a module cannot join a kind of a module it does not need.
func (s *Set) checkGraphEnds(kernel map[string]graph.Decl) error {
	nodeOwner := map[string]string{}
	for owner, d := range kernel {
		for _, n := range d.Nodes {
			nodeOwner[n.Name] = owner
		}
	}
	for _, m := range s.manifests {
		for _, n := range m.Graph.Nodes {
			nodeOwner[n.Name] = m.Name
		}
	}
	for _, m := range s.manifests {
		for _, e := range m.Graph.Edges {
			for _, end := range slices.Concat(e.From, e.To) {
				if end == graph.AnyResource {
					continue
				}
				switch owner, ok := nodeOwner[end]; {
				case !ok:
					return fmt.Errorf("%w: module %s: the graph edge kind %s joins kind %s, which nobody declares", ErrManifest, m.Name, e.Name, end)
				case owner != m.Name && !slices.Contains(m.Needs, owner) && !isKernel(kernel, owner):
					return fmt.Errorf("%w: module %s: the graph edge kind %s joins kind %s of module %s, which it does not need", ErrManifest, m.Name, e.Name, end, owner)
				}
			}
		}
	}
	return nil
}

func isKernel(kernel map[string]graph.Decl, owner string) bool {
	_, ok := kernel[owner]
	return ok
}

// KernelGraph are the kinds the kernel's own parts declare in the software graph, by part.
func KernelGraph() map[string]graph.Decl {
	return map[string]graph.Decl{projects.GraphName: projects.GraphDecl()}
}

// GraphRegistry is the catalog of the graph's kinds for the server: the kernel parts' kinds (AnyResource resolved to every kind of
// resource of the set) and each module's (resolved to the kinds of resource of the module and the modules it needs), sealed.
func (s *Set) GraphRegistry(kernel map[string]graph.Decl) (*graph.Registry, error) {
	if err := s.checkGraphEnds(kernel); err != nil {
		return nil, err
	}
	all := map[string][]string{}
	var every []string
	for _, m := range s.manifests {
		for _, r := range m.Resources {
			full := projects.FullKind(m.Name, r.Name)
			all[m.Name] = append(all[m.Name], full)
			every = append(every, full)
		}
	}
	reg := graph.NewRegistry()
	owners := make([]string, 0, len(kernel))
	for o := range kernel {
		owners = append(owners, o)
	}
	slices.Sort(owners)
	for _, o := range owners {
		if err := reg.Declare(o, graph.ResolveDecl(kernel[o], every)); err != nil {
			return nil, fmt.Errorf("%w: kernel part %s: %w", ErrManifest, o, err)
		}
	}
	for _, m := range s.manifests {
		if len(m.Graph.Nodes) == 0 && len(m.Graph.Edges) == 0 {
			continue
		}
		reach := slices.Clone(all[m.Name])
		for _, n := range m.Needs {
			reach = append(reach, all[n]...)
		}
		if err := reg.Declare(m.Name, graph.ResolveDecl(m.Graph, reach)); err != nil {
			return nil, fmt.Errorf("%w: module %s: %w", ErrManifest, m.Name, err)
		}
	}
	if err := reg.Seal(); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrManifest, err)
	}
	return reg, nil
}

// graphFor is the door of a module to the graph: none when the server gave no graph (a module that declares kinds then does not
// start); otherwise the module's own, which writes its kinds and reads its needs'.
func graphFor(g *graph.Graph, man Manifest) (*graph.Units, error) {
	if g == nil {
		if len(man.Graph.Nodes) > 0 || len(man.Graph.Edges) > 0 {
			return nil, fmt.Errorf("%w: module %s declares graph kinds and the kernel gave no graph", ErrStart, man.Name)
		}
		return nil, nil
	}
	return g.UnitsFor(man.Name, man.Needs, man.GraphReads), nil
}

// doorsFor are the doors a module is given to the kernel parts that need a check at start: the key service's sealer and the graph.
func doorsFor(d Deps, man Manifest) (*sealer.Units, *graph.Units, error) {
	forms, err := sealerFor(d.Crypt, man)
	if err != nil {
		return nil, nil, err
	}
	doors, err := graphFor(d.Graph, man)
	return forms, doors, err
}

// NewGraph is the software graph of the set: the catalog of the kernel's parts' kinds and the modules' (GraphRegistry), with the
// settings given (a setting left at zero is its default).
func (s *Set) NewGraph(set graph.Settings, opts ...graph.Option) (*graph.Graph, error) {
	reg, err := s.GraphRegistry(KernelGraph())
	if err != nil {
		return nil, err
	}
	g, err := graph.New(reg, set, opts...)
	if err != nil {
		return nil, fmt.Errorf("the graph: %w", err)
	}
	return g, nil
}

// ProjectHooks are the modules' hooks on the Projects, each with its module's name, for the Projects part (the part runs them in
// the order of the names).
func (s *Set) ProjectHooks() []projects.NamedHooks {
	var out []projects.NamedHooks
	for _, m := range s.manifests {
		if m.ProjectHooks != nil {
			out = append(out, projects.NamedHooks{Module: m.Name, Hooks: m.ProjectHooks})
		}
	}
	return out
}
