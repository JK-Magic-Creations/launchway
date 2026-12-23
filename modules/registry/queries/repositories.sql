-- name: GetRepository :one
-- The repository of the Organization with the name; no row when there is none.
SELECT id FROM registry.repositories WHERE org_id = @org_id AND name = @name::text AND deleted_at IS NULL;

-- name: LockRepository :one
-- The repository's row, locked until the transaction ends: the changes of its tags and manifests run one after the other. It does not
-- wait for the key-share locks that rows naming the repository take. No row when it has been deleted.
SELECT id FROM registry.repositories WHERE org_id = @org_id AND id = @id AND deleted_at IS NULL FOR NO KEY UPDATE;

-- name: CountRepositories :one
-- How many repositories the Organization has.
SELECT count(*) FROM registry.repositories WHERE org_id = @org_id AND deleted_at IS NULL;

-- name: InsertRepository :execrows
-- A repository of a name that has none.
INSERT INTO registry.repositories (org_id, id, name, created_by_kind, created_by, created_at)
VALUES (@org_id, @id, @name::text, @created_by_kind, @created_by, @now::timestamptz)
ON CONFLICT (org_id, name) WHERE deleted_at IS NULL DO NOTHING;

-- name: DescribeRepository :one
-- A repository of the Organization by its id.
SELECT id, name, created_by_kind, created_by, created_at FROM registry.repositories
WHERE org_id = @org_id AND id = @id AND deleted_at IS NULL;

-- name: ListRepositories :many
-- A page of the repositories in the order of their names, after the one given (empty for the first page).
SELECT id, name, created_by_kind, created_by, created_at FROM registry.repositories
WHERE org_id = @org_id AND deleted_at IS NULL AND name > @after::text
ORDER BY name LIMIT @page_size::int;

-- name: MarkRepositoryDeleted :execrows
UPDATE registry.repositories SET deleted_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND deleted_at IS NULL;

-- name: ListDeletedRepositories :many
-- Repositories that were deleted and have rows left, oldest deletion first.
SELECT id, name FROM registry.repositories WHERE org_id = @org_id AND deleted_at IS NOT NULL ORDER BY deleted_at, id LIMIT @batch::int;

-- name: PurgeRepository :execrows
-- The repository's own row, once nothing of it is left.
DELETE FROM registry.repositories WHERE org_id = @org_id AND id = @id AND deleted_at IS NOT NULL;
