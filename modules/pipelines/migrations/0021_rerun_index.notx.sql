CREATE INDEX CONCURRENTLY IF NOT EXISTS flights_org_id_rerun_of_idx ON pipelines.flights (org_id, rerun_of) WHERE rerun_of IS NOT NULL;
