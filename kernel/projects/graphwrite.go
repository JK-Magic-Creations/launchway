package projects

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The part writes what it knows into the software graph, in the transaction of the change that taught it: each Project is a node
// (projects.project, keyed by the Project's id) and each resource's home is an edge (projects.holds, from the Project to the
// module's node of the resource, which the module keys by the resource's id). The module writes its node before it places the
// resource, in the same unit: an edge whose resource has no node is refused (graph.ErrNoNode), and so is the placement.

// graphWriter is the name the part writes the graph under: the owner of its kinds.
const graphWriter = GraphName

// graphProject is a Project as its node holds it.
type graphProject struct {
	id       uuid.UUID
	name     string
	path     string
	archived bool
}

// movedProject is a Project below a Project that was renamed or moved, with the path it has now.
type movedProject = graphProject

// node is the node of a Project.
func (p graphProject) node() graph.Node {
	return graph.Node{
		Ref:   graph.Ref{Kind: "projects.project", Key: p.id.String()},
		Props: map[string]any{"name": p.name, "path": p.path, "archived": p.archived},
		How:   graph.Observed,
	}
}

// write sends batches to the graph, none larger than its setting, in the transaction.
func (s *Service) graphWrite(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, b graph.Batch) error {
	_, err := s.graphWriteChanged(ctx, tx, scope, b)
	return err
}

// graphWriteChanged is graphWrite that says whether the graph changed.
func (s *Service) graphWriteChanged(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, b graph.Batch) (bool, error) {
	if s.graph == nil {
		return false, nil
	}
	changed := false
	most := s.graph.Settings().MaxBatch
	// The graph writes a batch in the order of its ids; one that is cut in several is put in that order first, so the parts together
	// take the nodes in the order every other writer does.
	if len(b.Nodes) > most || len(b.Removes) > most {
		org := scope.Organization().ID()
		byID := func(x, y graph.Ref) int {
			i, j := graph.NodeID(org, x.Kind, x.Key), graph.NodeID(org, y.Kind, y.Key)
			return bytes.Compare(i[:], j[:])
		}
		b.Nodes, b.Removes = slices.Clone(b.Nodes), slices.Clone(b.Removes)
		slices.SortFunc(b.Nodes, func(x, y graph.Node) int { return byID(x.Ref, y.Ref) })
		slices.SortFunc(b.Removes, byID)
	}
	for len(b.Nodes)+len(b.Edges)+len(b.Ends)+len(b.Removes) > 0 {
		var part graph.Batch
		room := most
		take := func(n int) int { k := min(n, room); room -= k; return k }
		k := take(len(b.Nodes))
		part.Nodes, b.Nodes = b.Nodes[:k], b.Nodes[k:]
		k = take(len(b.Edges))
		part.Edges, b.Edges = b.Edges[:k], b.Edges[k:]
		k = take(len(b.Ends))
		part.Ends, b.Ends = b.Ends[:k], b.Ends[k:]
		k = take(len(b.Removes))
		part.Removes, b.Removes = b.Removes[:k], b.Removes[k:]
		r, err := s.graph.Write(ctx, tx, scope, graphWriter, part)
		if err != nil {
			return false, err
		}
		changed = changed || r.Changed()
	}
	return changed, nil
}

// graphProjects records the nodes of Projects, made or changed.
func (s *Service) graphProjects(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, ps []graphProject) error {
	if s.graph == nil || len(ps) == 0 {
		return nil
	}
	b := graph.Batch{Nodes: make([]graph.Node, 0, len(ps))}
	for _, p := range ps {
		b.Nodes = append(b.Nodes, p.node())
	}
	return s.graphWrite(ctx, tx, scope, b)
}

// graphProjectsRemoved ends the nodes of deleted Projects. A Project that is deleted holds nothing, so there is no edge of its own.
func (s *Service) graphProjectsRemoved(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, ids []uuid.UUID) error {
	if s.graph == nil || len(ids) == 0 {
		return nil
	}
	b := graph.Batch{Removes: make([]graph.Ref, 0, len(ids))}
	for _, id := range ids {
		b.Removes = append(b.Removes, graph.Ref{Kind: "projects.project", Key: id.String()})
	}
	return s.graphWrite(ctx, tx, scope, b)
}

// told gives the hooks and the graph the paths of a Project that was renamed or moved and of the Projects below it.
func (s *Service) told(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, r row, below []movedProject) error {
	all := make([]graphProject, 0, len(below)+1)
	all = append(all, graphProject{id: r.ID, name: r.Name, path: string(r.Path), archived: r.State == StateArchived})
	all = append(all, below...)
	ids := make([]uuid.UUID, len(all))
	paths := make([]string, len(all))
	for i, p := range all {
		ids[i], paths[i] = p.id, p.path
	}
	if err := s.pathsChanged(ctx, tx, scope.Organization().ID(), ids, paths); err != nil {
		return err
	}
	return s.graphProjects(ctx, tx, scope, all)
}

// holdRef is the edge's far end: the module's node of a resource, keyed by its id.
func holdRef(kind string, id uuid.UUID) graph.Ref { return graph.Ref{Kind: kind, Key: id.String()} }

func holdEdge(project uuid.UUID, kind string, id uuid.UUID) graph.Edge {
	return graph.Edge{Kind: "projects.holds", From: graph.Ref{Kind: "projects.project", Key: project.String()}, To: holdRef(kind, id), How: graph.Observed}
}

// graphHold records that a Project is the home of a resource.
// The node of the Project is written in the same batch: a Project made before the graph existed has none until the backfill reaches
// it, and the edge of a placement is refused without it.
func (s *Service) graphHold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project graphProject, kind string, id uuid.UUID) error {
	if s.graph == nil {
		return nil
	}
	return s.graphWrite(ctx, tx, scope, graph.Batch{Nodes: []graph.Node{project.node()}, Edges: []graph.Edge{holdEdge(project.id, kind, id)}})
}

// graphRehome ends the edge of the old home and begins the edge of the new one, together, with the node of the new home.
func (s *Service) graphRehome(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, from uuid.UUID, to graphProject, kind string, id uuid.UUID) error {
	if s.graph == nil {
		return nil
	}
	old := holdEdge(from, kind, id)
	return s.graphWrite(ctx, tx, scope, graph.Batch{
		Nodes: []graph.Node{to.node()},
		Ends:  []graph.EdgeEnd{{Kind: old.Kind, From: old.From, To: old.To}},
		Edges: []graph.Edge{holdEdge(to.id, kind, id)},
	})
}

// graphUnhold ends the edge of a resource that left the register.
func (s *Service) graphUnhold(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, project uuid.UUID, kind string, id uuid.UUID) error {
	if s.graph == nil {
		return nil
	}
	e := holdEdge(project, kind, id)
	return s.graphWrite(ctx, tx, scope, graph.Batch{Ends: []graph.EdgeEnd{{Kind: e.Kind, From: e.From, To: e.To}}})
}

// kernelViewer lets the part read the graph for its own answers: the operation that asked has checked who may.
type kernelViewer struct{}

func (kernelViewer) MayReadGraph(context.Context, tenancy.Scope) error { return nil }

// namesOf is the name each resource's module gave it in the graph (its node's property name), by the resource's id; a resource whose
// module wrote no node or no name is not in the answer. It is one read in a savepoint for the whole page (in chunks of the graph's
// page limit), so the part's statements after it are not held to indexes, and an error of it is returned, never swallowed.
func (s *Service) namesOf(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, rs []Resource) (map[uuid.UUID]string, error) {
	out := make(map[uuid.UUID]string, len(rs))
	if s.graph == nil || len(rs) == 0 {
		return out, nil
	}
	refs := make([]graph.Ref, 0, len(rs))
	byRef := make(map[graph.Ref]uuid.UUID, len(rs))
	for _, r := range rs {
		if _, ok := s.graph.NodeKind(r.Kind); !ok {
			continue
		}
		ref := holdRef(r.Kind, r.ID)
		refs, byRef[ref] = append(refs, ref), r.ID
	}
	for most := s.graph.Settings().MaxPage; len(refs) > 0; refs = refs[min(most, len(refs)):] {
		got, err := s.graph.NodesNow(ctx, tx, scope, kernelViewer{}, refs[:min(most, len(refs))])
		if err != nil {
			return nil, fmt.Errorf("projects: read the names of resources from the graph: %w", err)
		}
		for ref, props := range got {
			var p struct {
				Name string `json:"name"`
			}
			if json.Unmarshal(props, &p) == nil && p.Name != "" {
				out[byRef[ref]] = p.Name
			}
		}
	}
	return out, nil
}
