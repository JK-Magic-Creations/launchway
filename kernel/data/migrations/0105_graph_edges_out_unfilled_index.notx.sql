-- The edges out of a node that have no far id yet, which a read of some kinds looks at as well, and which the fill takes its batches
-- from. It is empty once every row is filled.
CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_edges_org_id_from_id_ended_at_to_id_idx ON kernel.graph_edges (org_id, from_id, ended_at, to_id) WHERE out_far_id IS NULL;
