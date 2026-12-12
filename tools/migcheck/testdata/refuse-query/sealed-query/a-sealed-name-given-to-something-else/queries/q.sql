-- name: A :many
SELECT id, w_sealed, n AS other_sealed FROM probe.t WHERE org_id = @org_id;
