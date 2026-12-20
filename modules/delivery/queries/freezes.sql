-- name: CountOpenFreezes :one
-- How many freezes have not ended or been lifted at the time.
SELECT count(*) FROM delivery.freezes
WHERE org_id = @org_id AND lifted_at IS NULL AND environment_deleted_at IS NULL AND ends_at > @at::timestamptz;

-- name: CreateFreeze :one
-- A new freeze of one environment, or of all of them when the environment is null.
INSERT INTO delivery.freezes (org_id, id, environment_id, environment_name, reason, starts_at, ends_at, created_at)
VALUES (@org_id, @id, sqlc.narg('environment_id'), @environment_name, @reason, @starts_at, @ends_at, now())
RETURNING *;

-- name: LockFreeze :one
-- The freeze of an id, locked for a change.
SELECT * FROM delivery.freezes WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: LiftFreeze :one
-- A freeze lifted at a time, when it was not lifted before.
UPDATE delivery.freezes SET lifted_at = @at::timestamptz WHERE org_id = @org_id AND id = @id AND lifted_at IS NULL
RETURNING *;

-- name: ListFreezes :many
-- A page of the freezes that have not ended or been lifted at the time, or of all when the time is null, newest end first, after the
-- end and id of the last one seen. A null environment lists them all; an environment lists its own and the Organization-wide ones.
SELECT * FROM delivery.freezes
WHERE org_id = @org_id
  AND (sqlc.narg('environment_id')::uuid IS NULL OR environment_id = sqlc.narg('environment_id')::uuid OR environment_id IS NULL)
  AND (sqlc.narg('current_at')::timestamptz IS NULL OR (lifted_at IS NULL AND environment_deleted_at IS NULL AND ends_at > sqlc.narg('current_at')::timestamptz))
  AND (ends_at, id) < (@after_end::timestamptz, @after_id::uuid)
ORDER BY ends_at DESC, id DESC
LIMIT @page_size::int;

-- name: FreezesInForce :many
-- The freezes in force at a time for an environment: its own and the Organization-wide ones, not lifted, started and not ended.
SELECT * FROM delivery.freezes
WHERE org_id = @org_id AND (environment_id = @environment_id OR environment_id IS NULL)
  AND lifted_at IS NULL AND environment_deleted_at IS NULL AND starts_at <= @at::timestamptz AND ends_at > @at::timestamptz
ORDER BY ends_at DESC, id
LIMIT @most::int;

-- name: EraseFreezes :execrows
-- A batch of an Organization's freezes, for its deletion; the ones of an environment would go with it, the ones of every environment do not.
DELETE FROM delivery.freezes
WHERE delivery.freezes.org_id = @org_id::uuid AND delivery.freezes.id IN (
    SELECT f.id FROM delivery.freezes f WHERE f.org_id = @org_id::uuid ORDER BY f.id LIMIT @batch::int
);

-- name: CloseFreezesOfEnvironment :execrows
-- The freezes of an environment that is being removed for good: they stay as history and hold nothing from then on.
UPDATE delivery.freezes SET environment_deleted_at = @at::timestamptz
WHERE org_id = @org_id AND environment_id = @environment_id AND environment_deleted_at IS NULL;
