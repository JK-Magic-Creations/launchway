-- name: A :one
SELECT length(w_sealed) FROM probe.t WHERE org_id = @org_id;
