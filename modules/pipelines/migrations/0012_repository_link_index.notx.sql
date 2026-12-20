CREATE INDEX CONCURRENTLY IF NOT EXISTS pipelines_org_id_repository_id_idx ON pipelines.pipelines (org_id, repository_id) WHERE repository_id IS NOT NULL;
