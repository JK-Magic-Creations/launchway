-- name: A :many
WITH s(a, b, c, d) AS (SELECT * FROM probe.t WHERE org_id = @org_id) SELECT b FROM s WHERE d = @guess::bytea ORDER BY d;
