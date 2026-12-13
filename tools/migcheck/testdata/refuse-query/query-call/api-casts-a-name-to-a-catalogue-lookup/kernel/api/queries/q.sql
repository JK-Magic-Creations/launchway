-- name: A :many
SELECT id FROM kernel.idempotency_keys WHERE 'kernel.organizations'::regclass IS NOT NULL;
