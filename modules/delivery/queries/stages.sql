-- name: CountStages :one
-- How many stages the Organization defines.
SELECT count(*) FROM delivery.stages WHERE org_id = @org_id;

-- name: CreateStage :one
-- A new stage. A key the Organization already has is refused by the unique index.
INSERT INTO delivery.stages (org_id, id, key, label, is_production_like, created_at, updated_at)
VALUES (@org_id, @id, @key, @label, @is_production_like, now(), now())
RETURNING *;

-- name: StageByKey :one
-- The stage of a key.
SELECT * FROM delivery.stages WHERE org_id = @org_id AND key = @key;

-- name: LockStage :one
-- The stage of a key, locked for a change.
SELECT * FROM delivery.stages WHERE org_id = @org_id AND key = @key FOR UPDATE;

-- name: ShareStage :one
-- The stage of a key, held against a change while another change reads what it means.
SELECT * FROM delivery.stages WHERE org_id = @org_id AND key = @key FOR SHARE;

-- name: UpdateStage :one
-- The new values of a stage, at the version that was read; no row when the version moved.
UPDATE delivery.stages SET label = @label, is_production_like = @is_production_like, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: DeleteStage :execrows
-- A stage removed.
DELETE FROM delivery.stages WHERE org_id = @org_id AND id = @id;

-- name: ListStages :many
-- A page of the stages in key order, after the key of the last one seen (empty for the first page).
SELECT * FROM delivery.stages WHERE org_id = @org_id AND key > @after::text ORDER BY key LIMIT @page_size::int;

-- name: EraseStages :execrows
-- A batch of an Organization's stages, for its deletion.
DELETE FROM delivery.stages
WHERE delivery.stages.org_id = @org_id::uuid AND delivery.stages.id IN (
    SELECT t.id FROM delivery.stages t WHERE t.org_id = @org_id::uuid ORDER BY t.id LIMIT @batch::int
);

-- name: EraseQuotaLocks :execrows
-- The lock rows of an Organization, for its deletion.
DELETE FROM delivery.quota_locks WHERE org_id = @org_id;
