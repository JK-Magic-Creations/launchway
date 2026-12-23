CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_org_id_needs_priority_run_at_id_idx ON kernel.jobs (org_id, needs, priority DESC, run_at, id) WHERE state = 'pending' AND needs IS NOT NULL;
