CREATE INDEX CONCURRENTLY IF NOT EXISTS job_orgs_needs_organization_id_idx ON kernel.job_orgs (organization_id) WHERE needs IS NOT NULL;
