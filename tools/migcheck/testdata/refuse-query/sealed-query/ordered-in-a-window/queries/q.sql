-- name: A :many
SELECT id, row_number() OVER (ORDER BY w_sealed) AS n FROM probe.t WHERE org_id = @org_id;
