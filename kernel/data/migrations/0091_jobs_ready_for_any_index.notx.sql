CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_org_id_priority_run_at_id_any_idx ON kernel.jobs (org_id, priority DESC, run_at, id) WHERE state = 'pending' AND needs IS NULL;
