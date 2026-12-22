-- name: InsertContent :exec
-- A content of the repository: what will hold an object of blob storage.
INSERT INTO registry.contents (org_id, id, repository_id, kind, started_by_kind, started_by, created_at, touched_at)
VALUES (@org_id, @id, @repository_id, @kind::text, @started_by_kind, @started_by, @now::timestamptz, @now::timestamptz);

-- name: SetContentObject :execrows
-- The object of an upload that has none yet, and the number of its writer.
UPDATE registry.contents SET object_id = @object_id::uuid, lease_token = @lease_token, touched_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND object_id IS NULL;

-- name: GetUpload :one
-- The upload under way of the repository; no row when there is none, or it is done.
SELECT object_id, lease_token FROM registry.contents
WHERE org_id = @org_id AND repository_id = @repository_id AND id = @id AND kind = 'blob' AND size IS NULL AND object_id IS NOT NULL;

-- name: TouchUpload :execrows
-- A part of the upload arrived.
UPDATE registry.contents SET touched_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND size IS NULL;

-- name: CompleteContent :execrows
-- The upload is done: the content holds its bytes.
UPDATE registry.contents SET size = @size::bigint, touched_at = @now::timestamptz WHERE org_id = @org_id AND id = @id AND size IS NULL;

-- name: ListUnreferencedContents :many
-- A batch of the contents nothing refers to and that have been left alone: an upload past its idle time, or a content past the grace.
SELECT c.id, c.object_id, c.kind, c.size FROM registry.contents c
WHERE c.org_id = @org_id
  AND ((c.size IS NULL AND c.touched_at < @idle_before::timestamptz) OR (c.size IS NOT NULL AND c.touched_at < @grace_before::timestamptz))
  AND NOT EXISTS (SELECT 1 FROM registry.links l WHERE l.org_id = c.org_id AND l.content_id = c.id)
  AND NOT EXISTS (SELECT 1 FROM registry.manifests m WHERE m.org_id = c.org_id AND m.content_id = c.id)
ORDER BY c.touched_at, c.id
LIMIT @batch::int
FOR UPDATE SKIP LOCKED;

-- name: DeleteContent :execrows
-- A content nothing refers to.
DELETE FROM registry.contents c
WHERE c.org_id = @org_id AND c.id = @id
  AND NOT EXISTS (SELECT 1 FROM registry.links l WHERE l.org_id = c.org_id AND l.content_id = c.id)
  AND NOT EXISTS (SELECT 1 FROM registry.manifests m WHERE m.org_id = c.org_id AND m.content_id = c.id);

-- name: TouchContent :execrows
-- The content is looked at again later.
UPDATE registry.contents SET touched_at = @now::timestamptz WHERE org_id = @org_id AND id = @id;

-- name: AnyLeft :one
-- Whether anything of the Organization is left for the collection to do in time: a link no manifest needs, or a content nothing
-- refers to.
SELECT (EXISTS (SELECT 1 FROM registry.links l WHERE l.org_id = @org_id
          AND NOT EXISTS (SELECT 1 FROM registry.manifest_needs n WHERE n.org_id = l.org_id AND n.link_id = l.id))
     OR EXISTS (SELECT 1 FROM registry.contents c WHERE c.org_id = @org_id
          AND NOT EXISTS (SELECT 1 FROM registry.links l WHERE l.org_id = c.org_id AND l.content_id = c.id)
          AND NOT EXISTS (SELECT 1 FROM registry.manifests m WHERE m.org_id = c.org_id AND m.content_id = c.id)))::boolean;
