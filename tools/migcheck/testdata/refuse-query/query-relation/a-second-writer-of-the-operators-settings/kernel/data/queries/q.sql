-- name: A :exec
DELETE FROM kernel.module_settings WHERE org_id = $1;
