-- The spans of the nodes of Projects, in the order of their ids: the Projects part looks through those that hold for those whose
-- Project is gone (a build from before the graph deleted it). Only the spans of that one kind are in it, and its predicate is one
-- an older build's insert cannot fail on, so it is applied before the rollout like the rest.
CREATE INDEX CONCURRENTLY IF NOT EXISTS graph_nodes_org_id_node_id_ended_at_idx ON kernel.graph_nodes (org_id, node_id, ended_at) WHERE kind_name = 'projects.project';
