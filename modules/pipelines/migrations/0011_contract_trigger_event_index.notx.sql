CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS flights_org_id_pipeline_id_trigger_event_key ON pipelines.flights (org_id, pipeline_id, trigger_event) WHERE trigger_event IS NOT NULL;
