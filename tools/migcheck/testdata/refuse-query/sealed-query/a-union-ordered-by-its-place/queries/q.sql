-- name: A :many
SELECT w_sealed, id FROM probe.t WHERE org_id = @org_id UNION ALL SELECT w_sealed, id FROM probe.t WHERE org_id = @org_id ORDER BY 1;
