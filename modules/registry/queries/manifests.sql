-- name: GetManifest :one
-- The manifest of the repository under a digest; no row when there is none.
SELECT m.id, m.content_id, c.object_id, m.media_type, m.size, m.digest_sealed FROM registry.manifests m
JOIN registry.contents c ON c.org_id = m.org_id AND c.id = m.content_id
WHERE m.org_id = @org_id AND m.repository_id = @repository_id AND m.digest_bidx = ANY(@digest_bidx::bytea[]);

-- name: GetManifestByID :one
-- A manifest of the repository by its id.
SELECT m.id, m.content_id, c.object_id, m.media_type, m.size, m.digest_sealed FROM registry.manifests m
JOIN registry.contents c ON c.org_id = m.org_id AND c.id = m.content_id
WHERE m.org_id = @org_id AND m.repository_id = @repository_id AND m.id = @id;

-- name: InsertManifest :exec
-- A manifest the repository does not hold. The repository's row is locked by the caller.
INSERT INTO registry.manifests (org_id, id, repository_id, content_id, digest_sealed, digest_bidx, media_type, size, total_size, pushed_by_kind, pushed_by, pushed_at)
VALUES (@org_id, @id, @repository_id, @content_id, @digest_sealed, @digest_bidx, @media_type::text, @size, @total_size, @pushed_by_kind, @pushed_by, @now::timestamptz);

-- name: InsertNeed :exec
-- One thing a manifest names: a link of its repository or a manifest of it.
INSERT INTO registry.manifest_needs (org_id, id, manifest_id, link_id, child_id)
VALUES (@org_id, @id, @manifest_id, sqlc.narg('link_id')::uuid, sqlc.narg('child_id')::uuid);

-- name: CountParents :one
-- How many manifests of the Organization name this one.
SELECT count(*) FROM registry.manifest_needs WHERE org_id = @org_id AND child_id = @child_id::uuid;

-- name: DeleteManifest :execrows
-- A manifest, and with it what it names.
DELETE FROM registry.manifests WHERE org_id = @org_id AND repository_id = @repository_id AND id = @id;
