CREATE INDEX CONCURRENTLY IF NOT EXISTS flights_org_id_pipeline_id_finished_at_idx ON pipelines.flights (org_id, pipeline_id, finished_at) INCLUDE (status) WHERE finished_at IS NOT NULL;
