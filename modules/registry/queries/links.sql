-- name: GetLink :one
-- The blob of the repository under a digest, as a pull sees it: one the collection has not marked.
SELECT l.id, l.content_id, c.object_id, c.size FROM registry.links l
JOIN registry.contents c ON c.org_id = l.org_id AND c.id = l.content_id
WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.digest_bidx = ANY(@digest_bidx::bytea[]) AND l.collected_at IS NULL;

-- name: ShareLink :one
-- GetLink with the link's row shared-locked until the transaction ends, so that a mount of it and its removal wait for each other.
SELECT l.id, l.content_id, c.object_id, c.size FROM registry.links l
JOIN registry.contents c ON c.org_id = l.org_id AND c.id = l.content_id
WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.digest_bidx = ANY(@digest_bidx::bytea[]) AND l.collected_at IS NULL
FOR SHARE;

-- name: PutLink :one
-- The blob of the repository under the digest. One that is there is kept and taken back if the collection had marked it.
INSERT INTO registry.links (org_id, id, repository_id, content_id, digest_sealed, digest_bidx, touched_at)
VALUES (@org_id, @id, @repository_id, @content_id, @digest_sealed, @digest_bidx, @now::timestamptz)
ON CONFLICT (org_id, repository_id, digest_bidx) DO UPDATE SET collected_at = NULL, touched_at = EXCLUDED.touched_at
RETURNING content_id;

-- name: TakeLink :one
-- The link a manifest names, locked for the rest of the transaction and taken back if the collection had marked it; no row when the
-- repository holds no such blob.
UPDATE registry.links l SET collected_at = NULL, touched_at = @now::timestamptz
FROM registry.contents c
WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.digest_bidx = ANY(@digest_bidx::bytea[])
  AND c.org_id = l.org_id AND c.id = l.content_id
RETURNING l.id, c.object_id, c.size;

-- name: ListIdleLinks :many
-- A page of the links nothing has touched for the grace, after the one given in the order of when they were last touched, and
-- whether a manifest needs each.
SELECT l.id, l.touched_at, (EXISTS (SELECT 1 FROM registry.manifest_needs n WHERE n.org_id = l.org_id AND n.link_id = l.id))::boolean AS needed
FROM registry.links l
WHERE l.org_id = @org_id AND l.collected_at IS NULL AND l.touched_at < @before::timestamptz
  AND (l.touched_at, l.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY l.touched_at, l.id
LIMIT @batch::int
FOR UPDATE SKIP LOCKED;

-- name: MarkLinks :execrows
-- Links no manifest needs stop being shown.
UPDATE registry.links k SET collected_at = @now::timestamptz
WHERE k.org_id = @org_id AND k.id = ANY(@ids::uuid[]) AND k.collected_at IS NULL
  AND NOT EXISTS (SELECT 1 FROM registry.manifest_needs n WHERE n.org_id = k.org_id AND n.link_id = k.id);

-- name: PurgeLinks :execrows
-- A batch of the links marked for longer than the grace are removed.
DELETE FROM registry.links k
WHERE k.org_id = @org_id AND k.id IN (
    SELECT l.id FROM registry.links l
    WHERE l.org_id = @org_id AND l.collected_at < @before::timestamptz
      AND NOT EXISTS (SELECT 1 FROM registry.manifest_needs n WHERE n.org_id = l.org_id AND n.link_id = l.id)
    ORDER BY l.collected_at, l.id LIMIT @batch::int
    FOR UPDATE SKIP LOCKED);

-- name: PurgeRepositoryLinks :execrows
DELETE FROM registry.links d WHERE d.org_id = @org_id AND d.id IN
    (SELECT x.id FROM registry.links x WHERE x.org_id = @org_id AND x.repository_id = @repository_id LIMIT @batch::int);

-- name: HasLink :one
-- The blob of the repository under a digest, whether the collection has marked it or not: what a manifest may take.
SELECT l.id, c.object_id, c.size FROM registry.links l
JOIN registry.contents c ON c.org_id = l.org_id AND c.id = l.content_id
WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.digest_bidx = ANY(@digest_bidx::bytea[]);

-- name: RepointLink :execrows
-- A blob that was sent again takes the place of one that can no longer be read.
UPDATE registry.links SET content_id = @content_id, collected_at = NULL, touched_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id;
