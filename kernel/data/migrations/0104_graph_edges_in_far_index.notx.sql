-- The walk into a node from the nodes of one kind.
CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_edges_org_id_to_id_in_far_id_ended_at_from_id_idx ON kernel.graph_edges (org_id, to_id, in_far_id, ended_at, from_id);
