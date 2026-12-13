CREATE INDEX CONCURRENTLY IF NOT EXISTS jobs_org_id_id_held_idx ON kernel.jobs (org_id, id) WHERE holds > 0;
