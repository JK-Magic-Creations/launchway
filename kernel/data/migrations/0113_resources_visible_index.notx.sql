-- The resources of a Project that are not private, in the order of their ids: the list of the public and internal ones reads no
-- private row through it. The list of every kind that also shows the caller's own private resources, and the list of one kind,
-- still read past private or other rows. An index on (org_id, project_id, kind_name, id) for the one-kind list is for a later
-- contract file.
CREATE INDEX CONCURRENTLY IF NOT EXISTS resources_org_id_project_id_id_idx ON kernel.resources (org_id, project_id, id) WHERE visibility <> 'private';
