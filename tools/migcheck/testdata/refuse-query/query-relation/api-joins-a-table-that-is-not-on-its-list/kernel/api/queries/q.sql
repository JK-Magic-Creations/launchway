-- name: A :many
SELECT k.id FROM kernel.idempotency_keys k JOIN kernel.organizations o ON o.id = k.org_id;
