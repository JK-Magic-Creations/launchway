CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS things_org_id_token_key ON probe.things (org_id, token);
