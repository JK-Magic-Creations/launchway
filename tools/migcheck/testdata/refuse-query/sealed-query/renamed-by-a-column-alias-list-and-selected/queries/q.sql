-- name: A :many
SELECT d FROM probe.t AS x(a, b, c, d) WHERE a = @org_id;
