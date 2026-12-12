-- name: A :many
SELECT id FROM probe.t WHERE org_id = @org_id AND w_sealed IN (SELECT w_sealed FROM probe.t WHERE org_id = @org_id);
