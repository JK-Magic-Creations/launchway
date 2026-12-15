-- name: A :many
WITH gone AS (UPDATE module_settings SET value = $2 WHERE org_id = $1 RETURNING id) SELECT id FROM gone;
