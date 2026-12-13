CREATE INDEX CONCURRENTLY IF NOT EXISTS things_org_id_id_idx ON probe.things (org_id, id) WHERE name <> '' AND note IS NOT NULL;
