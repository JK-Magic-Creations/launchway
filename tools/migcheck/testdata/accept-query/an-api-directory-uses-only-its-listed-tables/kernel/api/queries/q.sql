-- name: A :one
SELECT id FROM kernel.idempotency_keys WHERE id = $1;

-- name: B :many
SELECT org_id FROM kernel.organization_limits WHERE org_id = $1;

-- name: C :execrows
WITH gone AS (SELECT id FROM kernel.idempotency_keys WHERE id = $1) DELETE FROM kernel.idempotency_keys WHERE id IN (SELECT id FROM gone);
