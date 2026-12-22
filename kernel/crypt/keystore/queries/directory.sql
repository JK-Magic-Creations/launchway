-- name: ListDirectoryKeys :many
-- Every key of the directory, newest version last: at most 200 rows.
SELECT id, purpose, version, state, kek_ref, key_wrapped
FROM kernel.directory_keys
ORDER BY purpose, version
LIMIT 200;

-- name: InsertDirectoryKey :execrows
-- A new active version; a version another caller made first is left alone and counts as no row.
INSERT INTO kernel.directory_keys (id, purpose, version, state, kek_ref, key_wrapped)
VALUES (@id, @purpose, @version, 'active', @kek_ref, @key_wrapped)
ON CONFLICT DO NOTHING;

-- name: RetireDirectoryKey :exec
-- The active version of the purpose is retired: a newer one is being made in the same transaction.
UPDATE kernel.directory_keys SET state = 'retired', retired_at = now() WHERE purpose = @purpose AND state = 'active';
