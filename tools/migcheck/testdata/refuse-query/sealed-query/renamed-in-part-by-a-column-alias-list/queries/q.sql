-- name: A :many
SELECT b FROM probe.t AS t(a, b) WHERE a = @org_id;
