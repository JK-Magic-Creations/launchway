-- name: A :exec
DELETE FROM kernel.module_settings WHERE org_id = $1;

-- name: B :exec
UPDATE kernel.module_settings SET value = $2 WHERE org_id = $1;
