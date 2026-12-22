-- The nodes of one kind that hold now, in the order of their ids: the Projects part looks through its own nodes for those whose
-- Project is gone (a build from before the graph deleted it). Only the spans that hold are in it.
CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_nodes_org_id_kind_name_node_id_idx ON kernel.graph_nodes (org_id, kind_name, node_id) WHERE ended_at = 'infinity';
