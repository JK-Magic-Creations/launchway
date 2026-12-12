-- name: A :many
SELECT DISTINCT ON (1) w_sealed, id FROM probe.t WHERE org_id = @org_id ORDER BY 1, 2;
