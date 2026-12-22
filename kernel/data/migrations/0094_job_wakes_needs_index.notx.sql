CREATE INDEX CONCURRENTLY IF NOT EXISTS job_wakes_needs_organization_id_idx ON kernel.job_wakes (organization_id) WHERE needs IS NOT NULL;
