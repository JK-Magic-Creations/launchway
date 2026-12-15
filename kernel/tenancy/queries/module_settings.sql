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

-- name: ListOrganizationsGivenSettings :many
-- The Organizations of this cell, not deleted or being deleted, that the installation's trail says were ever given a value for a
-- setting of a module or had one taken away: where to look, across the wall the table is behind, for a value left over. The
-- table itself is then read for each of them (ListModuleSettingsOf); the trail only says which Organizations to ask. It reads
-- every entry of the two kinds (cell_entries_topic_txn_at_id_idx), which the operator writes by hand, for the report of the
-- start and of -check.
SELECT DISTINCT o.id
FROM kernel.cell_entries e
JOIN kernel.organizations o ON o.id = e.subject_org_id AND o.state IN ('active', 'suspended')
WHERE e.topic = ANY (@topics::text[])
ORDER BY o.id;

-- name: ListModuleSettingsOf :many
-- Every setting of a module the Organization has its own value for, by module and name.
SELECT module, name FROM kernel.module_settings WHERE org_id = @org_id ORDER BY module, name;
