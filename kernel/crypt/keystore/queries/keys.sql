-- name: ListKeys :many
-- Every key of one Organization, newest version last: one more row than crypt.MaxKeys at most, so that a list cut off is seen, read by the primary key's first column.
SELECT id, purpose, version, state, kek_ref, key_wrapped
FROM kernel.org_keys
WHERE org_id = @org_id
ORDER BY purpose, version
LIMIT 201;

-- name: InsertKey :execrows
-- A new active version; a version another caller made first is left alone and counts as no row.
INSERT INTO kernel.org_keys (org_id, id, purpose, version, state, kek_ref, key_wrapped)
VALUES (@org_id, @id, @purpose, @version, 'active', @kek_ref, @key_wrapped)
ON CONFLICT DO NOTHING;

-- name: RetireKey :execrows
UPDATE kernel.org_keys
SET state = 'retired', retired_at = now()
WHERE org_id = @org_id AND purpose = @purpose AND state = 'active';

-- name: RewrapKey :execrows
UPDATE kernel.org_keys
SET kek_ref = @kek_ref, key_wrapped = @key_wrapped, rewrapped_at = now()
WHERE org_id = @org_id AND id = @id AND state <> 'destroyed';

-- name: DestroyKeys :execrows
UPDATE kernel.org_keys
SET state = 'destroyed', key_wrapped = NULL, retired_at = COALESCE(retired_at, now())
WHERE org_id = @org_id AND state <> 'destroyed';
