CREATE INDEX CONCURRENTLY IF NOT EXISTS flights_org_id_pipeline_id_push_order_idx ON pipelines.flights (org_id, pipeline_id, trigger_push_order) WHERE trigger_push_order IS NOT NULL;
