-- name: A :many
SELECT id, rank() OVER (PARTITION BY w_sealed ORDER BY id) AS n FROM probe.t WHERE org_id = @org_id;
