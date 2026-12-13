-- name: A :many
SELECT b FROM probe.t AS t(a, b, c, d) WHERE a = @org_id AND d = @guess::bytea ORDER BY d;
