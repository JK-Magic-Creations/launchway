CREATE INDEX CONCURRENTLY IF NOT EXISTS role_replicas_pending_created_at_idx ON kernel.role_replicas (created_at) WHERE state = 'pending';
