-- name: InsertScheme :one
-- A new identifier scheme.
INSERT INTO inventory.identifier_schemes (org_id, id, key, label, pattern, is_unique, levels, required_levels)
VALUES (@org_id, @id, @key, @label, @pattern, @is_unique, @levels::text[], @required_levels::text[])
RETURNING *;

-- name: GetSchemeByKey :one
SELECT * FROM inventory.identifier_schemes WHERE org_id = @org_id AND key = @key;

-- name: LockSchemeByKey :one
-- A scheme locked for a change.
SELECT * FROM inventory.identifier_schemes WHERE org_id = @org_id AND key = @key FOR UPDATE;

-- name: ListSchemes :many
-- A page of the schemes in the order of their keys, after the key of the last one seen; state is empty for every scheme, active or
-- retired for those.
SELECT * FROM inventory.identifier_schemes
WHERE org_id = @org_id AND key > @after::text
  AND (@state::text = '' OR (retired_at IS NOT NULL) = (@state::text = 'retired'))
ORDER BY key
LIMIT @page_size::int;

-- name: SchemesByIDs :many
-- The schemes named, for the answer that shows the identifiers of a page.
SELECT * FROM inventory.identifier_schemes WHERE org_id = @org_id AND id = ANY (@ids::uuid[]);

-- name: RetireScheme :one
-- A scheme retired at the version that was read; no row when the version moved.
UPDATE inventory.identifier_schemes SET retired_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: CountSchemes :one
-- How many schemes the Organization has, counted up to a bound.
SELECT count(*) FROM (SELECT 1 FROM inventory.identifier_schemes WHERE org_id = @org_id LIMIT @bound::int) AS counted;

-- name: RequiredSchemes :many
-- The schemes in use that records of a level must carry.
SELECT * FROM inventory.identifier_schemes WHERE org_id = @org_id AND retired_at IS NULL AND @level::text = ANY (required_levels) ORDER BY key;

-- name: EraseSchemes :execrows
-- A batch of an Organization's schemes, for its deletion.
DELETE FROM inventory.identifier_schemes
WHERE inventory.identifier_schemes.org_id = @org_id::uuid AND inventory.identifier_schemes.id IN (
    SELECT s.id FROM inventory.identifier_schemes s WHERE s.org_id = @org_id::uuid ORDER BY s.id LIMIT @batch::int
);
