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

-- name: ListSettingEntries :many
-- One page of the installation's trail of one kind (a value given or taken away for a setting of a module) for the Organizations
-- of this cell that are not deleted or being deleted, oldest first, after a position (cell_entries_topic_txn_at_id_idx; the filter
-- is written as topic = ANY (one kind) and the order names it, as ListCellEntriesOfKind does). The table of values is behind the
-- wall and no work bound to no Organization can read it; the entries say which Organizations to look at. A caller reads the pages
-- one after another, so what it reads in all is bounded by the page and by the time it gives itself.
SELECT e.txn_at, e.id, o.id AS org_id, COALESCE(e.facts->>'module', '')::text AS module, COALESCE(e.facts->>'setting', '')::text AS setting
FROM kernel.cell_entries e
JOIN kernel.organizations o ON o.id = e.subject_org_id AND o.home_cell = @home_cell AND o.state IN ('active', 'suspended')
WHERE e.topic = ANY (ARRAY[@topic::text]) AND (e.txn_at, e.id) > (@after_at::timestamptz, @after_id::uuid)
ORDER BY e.topic, e.txn_at, e.id
LIMIT @page_size::int;

-- name: ListModuleSettingsOf :many
-- One page of the settings of a module the Organization has its own value for, by module and name, after the one named.
SELECT module, name FROM kernel.module_settings
WHERE org_id = @org_id AND (module, name) > (@after_module::text, @after_name::text)
ORDER BY module, name
LIMIT @page_size::int;
