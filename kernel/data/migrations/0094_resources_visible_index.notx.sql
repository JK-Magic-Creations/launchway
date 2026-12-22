-- The resources of a Project that are not private, in the order of their ids: a list for a caller who may not see the private ones
-- reads none of them.
CREATE INDEX CONCURRENTLY IF NOT EXISTS resources_org_id_project_id_id_idx ON kernel.resources (org_id, project_id, id) WHERE visibility <> 'private';
