-- The resources that follow one resource: a move and a removal of it look for them.
CREATE INDEX CONCURRENTLY IF NOT EXISTS resources_org_id_follows_id_id_idx ON kernel.resources (org_id, follows_id, id) WHERE follows_id IS NOT NULL;
