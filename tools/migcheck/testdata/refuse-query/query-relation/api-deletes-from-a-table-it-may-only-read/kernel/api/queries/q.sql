-- name: A :exec
DELETE FROM kernel.organization_limits WHERE org_id = $1;
