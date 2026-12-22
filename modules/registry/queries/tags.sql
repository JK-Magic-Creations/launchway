-- name: GetTag :one
-- The tag of the repository; no row when there is none.
SELECT id, manifest_id FROM registry.tags WHERE org_id = @org_id AND repository_id = @repository_id AND name_key = @name_key;

-- name: CountTags :one
-- How many tags the repository has.
SELECT count(*) FROM registry.tags WHERE org_id = @org_id AND repository_id = @repository_id;

-- name: InsertTag :exec
-- A tag the repository does not have. The repository's row is locked by the caller.
INSERT INTO registry.tags (org_id, id, repository_id, name, name_key, manifest_id, moved_by_kind, moved_by, moved_at)
VALUES (@org_id, @id, @repository_id, @name::text, @name_key, @manifest_id, @moved_by_kind, @moved_by, @now::timestamptz);

-- name: MoveTag :execrows
-- A tag names another manifest.
UPDATE registry.tags SET manifest_id = @manifest_id, moved_by_kind = @moved_by_kind, moved_by = @moved_by, moved_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id;

-- name: DeleteTag :execrows
DELETE FROM registry.tags WHERE org_id = @org_id AND id = @id;

-- name: ListManifestTags :many
-- The tags that name the manifest.
SELECT id, name FROM registry.tags WHERE org_id = @org_id AND manifest_id = @manifest_id ORDER BY name_key LIMIT @page_size::int;

-- name: ListTags :many
-- A page of the tags of the repository in the order of their names' bytes, after the one given (empty for the first page).
SELECT name FROM registry.tags
WHERE org_id = @org_id AND repository_id = @repository_id AND name_key > @after::bytea
ORDER BY name_key LIMIT @page_size::int;
