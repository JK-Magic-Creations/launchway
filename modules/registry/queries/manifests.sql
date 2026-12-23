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

-- name: InsertNeeds :exec
-- What a manifest names: a row for each place of the three lists, which are of one length. The nil id stands for no link, or no
-- child.
INSERT INTO registry.manifest_needs (org_id, id, manifest_id, link_id, child_id)
SELECT @org_id, n.id, @manifest_id, NULLIF(n.link, '00000000-0000-0000-0000-000000000000'::uuid), NULLIF(n.child, '00000000-0000-0000-0000-000000000000'::uuid)
FROM (SELECT unnest(@ids::uuid[]) AS id, unnest(@links::uuid[]) AS link, unnest(@children::uuid[]) AS child) AS n;

-- name: CountParents :one
-- How many manifests of the Organization name this one.
SELECT count(*) FROM registry.manifest_needs WHERE org_id = @org_id AND child_id = @child_id::uuid;

-- name: DeleteManifest :execrows
-- A manifest, and with it what it names.
DELETE FROM registry.manifests WHERE org_id = @org_id AND repository_id = @repository_id AND id = @id;

-- name: ListRepositoryManifests :many
-- A page of the manifests of the repository in the order of their ids, after the one given.
SELECT id, digest_sealed, media_type, size, total_size, pushed_by_kind, pushed_by, pushed_at FROM registry.manifests
WHERE org_id = @org_id AND repository_id = @repository_id AND id > @after
ORDER BY id LIMIT @page_size::int;

-- name: CountRepositoryManifests :one
SELECT count(*) FROM registry.manifests WHERE org_id = @org_id AND repository_id = @repository_id;

-- name: PurgeRepositoryNeeds :execrows
-- What the manifests of a deleted repository name: removed before the manifests and links it holds.
DELETE FROM registry.manifest_needs d WHERE d.org_id = @org_id AND d.id IN
    (SELECT n.id FROM registry.manifest_needs n JOIN registry.manifests m ON m.org_id = n.org_id AND m.id = n.manifest_id
     WHERE n.org_id = @org_id AND m.repository_id = @repository_id LIMIT @batch::int);

-- name: PurgeRepositoryManifests :execrows
DELETE FROM registry.manifests d WHERE d.org_id = @org_id AND d.id IN
    (SELECT x.id FROM registry.manifests x WHERE x.org_id = @org_id AND x.repository_id = @repository_id LIMIT @batch::int);

-- name: SetManifestContent :execrows
-- A manifest that was sent again takes the place of bytes that can no longer be read.
UPDATE registry.manifests SET content_id = @content_id WHERE org_id = @org_id AND id = @id;
