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

-- name: ListRepositoryTags :many
-- A page of the tags of the repository with the manifest each names, after the name given (empty for the first page).
SELECT t.name, t.moved_by_kind, t.moved_by, t.moved_at, m.id AS manifest_id, m.digest_sealed, m.media_type, m.size, m.total_size
FROM registry.tags t JOIN registry.manifests m ON m.org_id = t.org_id AND m.id = t.manifest_id
WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.name_key > @after::bytea
ORDER BY t.name_key LIMIT @page_size::int;

-- name: PurgeRepositoryTags :execrows
DELETE FROM registry.tags d WHERE d.org_id = @org_id AND d.id IN
    (SELECT x.id FROM registry.tags x WHERE x.org_id = @org_id AND x.repository_id = @repository_id LIMIT @batch::int);
