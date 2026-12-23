-- The resources of a Project that are not private, in the order of their ids. A resource is private, organization or public. Only
-- the list of one kind for a caller who may not see the private ones uses this index: it reads no private row, though it still
-- reads past rows of other kinds. The list of every kind does not use it. An index on (org_id, project_id, kind_name, id) for the
-- one-kind list is for a later contract file.
CREATE INDEX CONCURRENTLY IF NOT EXISTS resources_org_id_project_id_id_idx ON kernel.resources (org_id, project_id, id) WHERE visibility <> 'private';
