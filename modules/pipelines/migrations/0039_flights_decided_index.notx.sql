CREATE INDEX CONCURRENTLY IF NOT EXISTS flights_org_id_pipeline_id_ref_number_idx ON pipelines.flights (org_id, pipeline_id, ref, number) WHERE status IN ('succeeded', 'failed');
