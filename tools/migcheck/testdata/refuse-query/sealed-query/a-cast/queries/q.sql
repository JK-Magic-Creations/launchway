-- name: A :one
SELECT w_sealed::text FROM probe.t WHERE org_id = @org_id;
