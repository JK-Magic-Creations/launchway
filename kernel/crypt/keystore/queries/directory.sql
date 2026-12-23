-- name: ListDirectoryKeys :many
-- Every key of the directory, newest version last: one more row than crypt.MaxKeys at most, so that a list cut off is seen.
SELECT id, purpose, version, state, kek_ref, key_wrapped
FROM kernel.directory_keys
ORDER BY purpose, version
LIMIT 201;

-- name: InsertDirectoryKey :execrows
-- A new active version; a version another caller made first is left alone and counts as no row.
INSERT INTO kernel.directory_keys (id, purpose, version, state, kek_ref, key_wrapped)
VALUES (@id, @purpose, @version, 'active', @kek_ref, @key_wrapped)
ON CONFLICT DO NOTHING;

-- name: RetireDirectoryKey :exec
-- The active version of the purpose is retired: a newer one is being made in the same transaction.
UPDATE kernel.directory_keys SET state = 'retired', retired_at = now() WHERE purpose = @purpose AND state = 'active';

-- name: ListPeerKeys :many
-- Every peer key, newest version last: one more row than crypt.MaxKeys at most, so that a list cut off is seen.
SELECT id, version, state, kek_ref, key_wrapped
FROM kernel.peer_keys
ORDER BY version
LIMIT 201;

-- name: InsertPeerKey :execrows
-- A new active version; a version another caller made first is left alone and counts as no row.
INSERT INTO kernel.peer_keys (id, version, state, kek_ref, key_wrapped)
VALUES (@id, @version, 'active', @kek_ref, @key_wrapped)
ON CONFLICT DO NOTHING;

-- name: RetirePeerKey :exec
-- The active version is retired: a newer one is being made in the same transaction.
UPDATE kernel.peer_keys SET state = 'retired', retired_at = now() WHERE state = 'active';

-- name: RewrapDirectoryKey :execrows
UPDATE kernel.directory_keys SET kek_ref = @kek_ref, key_wrapped = @key_wrapped WHERE id = @id;

-- name: RewrapPeerKey :execrows
UPDATE kernel.peer_keys SET kek_ref = @kek_ref, key_wrapped = @key_wrapped WHERE id = @id;
