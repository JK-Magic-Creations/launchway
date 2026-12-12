-- name: A :one
SELECT id FROM probe.t WHERE org_id = @org_id AND w_sealed = @x;
