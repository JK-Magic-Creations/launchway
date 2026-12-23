CREATE INDEX CONCURRENTLY IF NOT EXISTS flights_org_id_pipeline_id_failed_at_idx ON pipelines.flights (org_id, pipeline_id, finished_at) WHERE finished_at IS NOT NULL AND status = 'failed';
