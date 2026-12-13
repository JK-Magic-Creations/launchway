CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS things_org_id_code_key ON probe.things (org_id, code);
