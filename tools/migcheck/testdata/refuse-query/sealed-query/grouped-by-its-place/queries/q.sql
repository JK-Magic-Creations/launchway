-- name: A :many
SELECT w_sealed, count(*) FROM probe.t WHERE org_id = @org_id GROUP BY 1;
