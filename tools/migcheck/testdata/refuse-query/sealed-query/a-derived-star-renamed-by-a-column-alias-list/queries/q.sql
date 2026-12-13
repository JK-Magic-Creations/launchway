-- name: A :many
SELECT b FROM (SELECT * FROM probe.t WHERE org_id = @org_id) AS s(a, b, c, d) WHERE d = @guess::bytea ORDER BY d;
