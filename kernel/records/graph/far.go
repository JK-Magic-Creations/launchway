package graph

import (
	"slices"

	"github.com/google/uuid"
)

// farNamespace is the namespace of the ids of the far ends of edges. It never changes: rows written by every release carry ids
// derived in it.
func farNamespace() uuid.UUID {
	return uuid.UUID{0x2c, 0x94, 0x6a, 0x51, 0x0e, 0x37, 0x5b, 0xd2, 0x8f, 0x40, 0x6e, 0x19, 0xc3, 0x58, 0xa7, 0x04}
}

// FarID stands, in the edge tables' indexes, for an edge of a kind whose node at the other end is of a kind. It is derived here and
// nowhere else, and never changes between releases.
func FarID(edgeKind, nodeKind string) uuid.UUID {
	name := append(append(append(make([]byte, 0, len(edgeKind)+1+len(nodeKind)), edgeKind...), 0), nodeKind...)
	return uuid.NewSHA1(farNamespace(), name)
}

// farIDs are the far ids of the edges of the kinds given, the way dir, whose node at the other end is of an allowed kind. A kind of
// edge never stops joining a kind of node it has joined, so the kinds it declares are all it holds.
func (g *Graph) farIDs(dir Direction, edgeKinds, allowed []string) []uuid.UUID {
	var out []uuid.UUID
	for _, k := range edgeKinds {
		d, ok := g.reg.edge(k)
		if !ok {
			continue
		}
		far := d.kind.To
		if dir == In {
			far = d.kind.From
		}
		for _, n := range far {
			if slices.Contains(allowed, n) {
				out = append(out, FarID(k, n))
			}
		}
	}
	return out
}
