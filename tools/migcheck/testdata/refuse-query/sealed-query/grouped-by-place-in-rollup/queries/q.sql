-- name: A :many
SELECT w_sealed, count(*) AS c FROM probe.t WHERE org_id = @org_id GROUP BY ROLLUP (1);
