-- name: A :many
SELECT id FROM probe.t t WHERE org_id = @org_id ORDER BY t;
