CREATE INDEX CONCURRENTLY IF NOT EXISTS step_attempts_org_id_may_run_until_idx ON pipelines.step_attempts (org_id, may_run_until_at) WHERE may_run_until_at IS NOT NULL;
