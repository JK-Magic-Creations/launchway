package projects

import "github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"

// GraphName is the owner name of the kinds the part declares in the software graph.
const GraphName = "projects"

// projectKind is the kind of the node of a Project.
const projectKind = "projects.project"

// GraphDecl is what the part declares of the software graph: a Project is a node, and a Project holds a resource (of any kind a
// module registers) by an edge, which the part writes in the transaction that places, moves or removes the resource. The module
// that owns a resource owns its node, and declares it (the manifest's Graph); the part only holds it. The part writes them (graphwrite.go).
func GraphDecl() graph.Decl {
	return graph.Decl{
		Nodes: []graph.NodeKind{{
			Name: projectKind, Explain: "a Project of an Organization, by its id",
			Props: []graph.Prop{{Name: "name", Type: graph.PropString, Max: 63}, {Name: "path", Type: graph.PropString, Max: maxPathBytes}, {Name: "archived", Type: graph.PropBool}},
		}},
		Edges: []graph.EdgeKind{{
			Name: "projects.holds", Explain: "a Project is the home of a resource",
			From: []string{"projects.project"}, To: []string{graph.AnyResource},
			MaxSpans: holdsMaxSpans, Pins: true, KeepsEveryGap: true,
		}},
		// A module that opts in (Manifest.GraphReads) sees which Project holds its own resources and the Project's name and path: not
		// whether it is archived, and not the Projects' edges to the resources of modules it does not need.
		Shared: []graph.Shared{{Kind: "projects.project", Props: []string{"name", "path"}}, {Kind: "projects.holds"}},
	}
}

// holdsMaxSpans is the most spans one edge of a resource held in a Project may have: high, as people make and end it, and still a
// cap, so that nothing grows without bound. A move that would pass it is refused (a conflict, with a plain sentence).
const holdsMaxSpans = 100000
