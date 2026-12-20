CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_edges_org_id_from_id_kind_name_to_id_ended_at_idx ON kernel.graph_edges (org_id, from_id, kind_name, to_id, ended_at);
