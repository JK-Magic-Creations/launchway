-- name: A :one
SELECT sqlc.embed(t) FROM probe.t WHERE org_id = @org_id;
