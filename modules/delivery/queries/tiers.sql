-- name: CountTiers :one
-- How many tiers the Organization defines.
SELECT count(*) FROM delivery.tiers WHERE org_id = @org_id;

-- name: CreateTier :one
-- A new tier. A key the Organization already has is refused by the unique index.
INSERT INTO delivery.tiers (org_id, id, key, label, production_like, created_at, updated_at)
VALUES (@org_id, @id, @key, @label, @production_like, now(), now())
RETURNING *;

-- name: TierByKey :one
-- The tier of a key.
SELECT * FROM delivery.tiers WHERE org_id = @org_id AND key = @key;

-- name: LockTier :one
-- The tier of a key, locked for a change.
SELECT * FROM delivery.tiers WHERE org_id = @org_id AND key = @key FOR UPDATE;

-- name: UpdateTier :one
-- The new values of a tier, at the version that was read; no row when the version moved.
UPDATE delivery.tiers SET label = @label, production_like = @production_like, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: DeleteTier :execrows
-- A tier removed.
DELETE FROM delivery.tiers WHERE org_id = @org_id AND id = @id;

-- name: ListTiers :many
-- A page of the tiers in key order, after the key of the last one seen (empty for the first page).
SELECT * FROM delivery.tiers WHERE org_id = @org_id AND key > @after::text ORDER BY key LIMIT @page_size::int;

-- name: EraseTiers :execrows
-- A batch of an Organization's tiers, for its deletion.
DELETE FROM delivery.tiers
WHERE delivery.tiers.org_id = @org_id::uuid AND delivery.tiers.id IN (
    SELECT t.id FROM delivery.tiers t WHERE t.org_id = @org_id::uuid ORDER BY t.id LIMIT @batch::int
);

-- name: EraseQuotaLocks :execrows
-- The lock rows of an Organization, for its deletion.
DELETE FROM delivery.quota_locks WHERE org_id = @org_id;
