-- The walk out of a node to the nodes of one kind.
CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_edges_org_id_from_id_out_far_id_ended_at_to_id_idx ON kernel.graph_edges (org_id, from_id, out_far_id, ended_at, to_id);
