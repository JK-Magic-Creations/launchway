-- name: A :many
SELECT b FROM (SELECT org_id, id, n, w_sealed FROM probe.t WHERE org_id = @org_id) AS s(a, b, c, d) ORDER BY d;
