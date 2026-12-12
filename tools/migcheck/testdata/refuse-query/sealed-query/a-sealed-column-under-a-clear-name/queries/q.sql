-- name: A :many
SELECT id, w_sealed AS v FROM probe.t WHERE org_id = @org_id;
