-- The same for the edges into a node.
CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_edges_org_id_to_id_ended_at_from_id_idx ON kernel.graph_edges (org_id, to_id, ended_at, from_id) WHERE in_far_id IS NULL;
