CREATE INDEX CONCURRENTLY IF NOT EXISTS things_org_id_name_idx ON probe.things (org_id, name) WHERE note IS NULL;
