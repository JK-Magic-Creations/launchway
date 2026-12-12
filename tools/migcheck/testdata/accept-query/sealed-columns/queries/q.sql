-- name: Get :one
SELECT id, w_sealed, k_wrapped FROM probe.t WHERE org_id = @org_id AND id = @id;

-- name: Find :many
SELECT id FROM probe.t WHERE org_id = @org_id AND e_bidx = ANY(@candidates::bytea[]) AND w_sealed IS NOT NULL;

-- name: Put :one
INSERT INTO probe.t (org_id, id, w_sealed, k_wrapped, e_bidx) VALUES (@org_id, @id, @w_sealed, @k_wrapped, @e_bidx) RETURNING w_sealed;

-- name: Change :exec
UPDATE probe.t SET w_sealed = @w_sealed, k_wrapped = sqlc.arg(k_wrapped), e_bidx = @e_bidx::bytea WHERE org_id = @org_id AND id = @id;

-- name: Upsert :exec
INSERT INTO probe.t (org_id, id, w_sealed) VALUES (@org_id, @id, @w_sealed) ON CONFLICT (org_id, id) DO UPDATE SET w_sealed = excluded.w_sealed;

-- name: Everything :many
SELECT * FROM probe.t WHERE org_id = @org_id;

-- name: Bump :exec
UPDATE probe.t SET n = n + 1 WHERE org_id = @org_id AND id = @id;

-- name: Clear :exec
UPDATE probe.t SET w_sealed = NULL, k_wrapped = NULL WHERE org_id = @org_id AND id = @id;

-- name: PutMany :exec
INSERT INTO probe.t (org_id, id, w_sealed) SELECT @org_id::uuid, unnest(@ids::uuid[]), unnest(@w_sealeds_sealed::bytea[]);
