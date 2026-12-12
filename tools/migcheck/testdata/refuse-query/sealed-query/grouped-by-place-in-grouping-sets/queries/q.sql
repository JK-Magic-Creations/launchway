-- name: A :many
SELECT n, w_sealed, count(*) AS c FROM probe.t WHERE org_id = @org_id GROUP BY GROUPING SETS ((n), (2));
