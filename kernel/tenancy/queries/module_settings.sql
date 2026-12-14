-- name: FindModuleSetting :many
-- The Organization's own value for a setting of a module, if the operator gave one: no row means the cell's value.
SELECT value FROM kernel.module_settings WHERE org_id = @org_id AND module = @module AND name = @name LIMIT 1;

-- name: SetModuleSetting :one
INSERT INTO kernel.module_settings (org_id, id, module, name, value)
VALUES (@org_id, @id, @module, @name, @value)
ON CONFLICT (org_id, module, name) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
RETURNING value;

-- name: ClearModuleSetting :execrows
DELETE FROM kernel.module_settings WHERE org_id = @org_id AND module = @module AND name = @name;
