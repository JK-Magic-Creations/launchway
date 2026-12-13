CREATE INDEX CONCURRENTLY IF NOT EXISTS things_org_id_idx ON probe.things (org_id) WHERE note IS NULL;
