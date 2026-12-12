-- name: A :many
SELECT id FROM probe.t WHERE org_id = @org_id ORDER BY w_sealed;
