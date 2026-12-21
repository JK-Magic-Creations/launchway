-- name: ListLevelNames :many
-- The names the Organization gave its levels.
SELECT * FROM inventory.level_names WHERE org_id = @org_id ORDER BY level;

-- name: SetLevelName :one
-- The names of a level, made or changed.
INSERT INTO inventory.level_names (org_id, id, level, singular, plural)
VALUES (@org_id, @id, @level, @singular, @plural)
ON CONFLICT (org_id, level) DO UPDATE SET singular = @singular, plural = @plural, version = inventory.level_names.version + 1, updated_at = now()
RETURNING *;

-- name: ClearLevelName :execrows
-- A level back to its default names.
DELETE FROM inventory.level_names WHERE org_id = @org_id AND level = @level;

-- name: EraseLevelNames :execrows
-- A batch of an Organization's level names, for its deletion.
DELETE FROM inventory.level_names
WHERE inventory.level_names.org_id = @org_id::uuid AND inventory.level_names.id IN (
    SELECT l.id FROM inventory.level_names l WHERE l.org_id = @org_id::uuid ORDER BY l.id LIMIT @batch::int
);
