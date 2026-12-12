-- name: A :many
SELECT w_sealed FROM probe.t WHERE org_id = @org_id INTERSECT SELECT w_sealed FROM probe.t WHERE org_id = @org_id;
