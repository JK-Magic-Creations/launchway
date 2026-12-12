-- name: A :many
SELECT t.*, id FROM probe.t t WHERE org_id = @org_id ORDER BY 5;
