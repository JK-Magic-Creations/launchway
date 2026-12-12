-- name: A :many
SELECT DISTINCT w_sealed FROM probe.t WHERE org_id = @org_id;
