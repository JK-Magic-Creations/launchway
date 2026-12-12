-- name: A :many
SELECT (t).w_sealed AS w FROM probe.t t WHERE org_id = @org_id;
