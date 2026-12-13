CREATE INDEX CONCURRENTLY IF NOT EXISTS things_parent_idx ON probe.things (org_id, parent_id);
