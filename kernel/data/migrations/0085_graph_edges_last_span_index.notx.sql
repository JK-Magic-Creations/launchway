CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_edges_org_id_from_id_to_id_ended_at_idx ON kernel.graph_edges (org_id, from_id, to_id, ended_at);
