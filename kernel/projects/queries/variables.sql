-- name: VariablesNamed :many
-- The rows of some names at the Organization and at one Project, for resolving them together. A nil Project reads the
-- Organization's alone.
SELECT id, project_id, name, environment, type_name, value, description, is_trusted_only, is_locked, version, updated_at
FROM kernel.variables
WHERE org_id = @org_id AND (project_id IS NULL OR project_id = sqlc.narg(project_id))
  AND (cardinality(@names::text[]) = 0 OR name = ANY (@names::text[]))
ORDER BY name, project_id NULLS FIRST, environment
LIMIT @row_limit;

-- name: LockVariableName :many
-- The rows of one name at the Organization and at one Project, held for a change. Every writer of a variable reads it here first,
-- and the rows are locked in this order, the Organization's before a Project's: a change sees the one before it, whole.
SELECT id, project_id, name, environment, type_name, value, description, is_trusted_only, is_locked, version, updated_at
FROM kernel.variables
WHERE org_id = @org_id AND (project_id IS NULL OR project_id = sqlc.narg(project_id)) AND name = @name
ORDER BY name, project_id NULLS FIRST, environment
LIMIT @row_limit
FOR UPDATE;

-- name: VariableCount :one
SELECT count(*) FROM kernel.variables WHERE org_id = @org_id AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id);

-- name: InsertVariable :execrows
-- A first value. No row is written when another has been written for the name, level and environment meanwhile.
INSERT INTO kernel.variables (org_id, id, project_id, name, environment, type_name, value, description, is_trusted_only, updated_at)
VALUES (@org_id, @id, sqlc.narg(project_id), @name, @environment, @type_name, @value, @description, @is_trusted_only, @updated_at)
ON CONFLICT DO NOTHING;

-- name: UpdateVariable :exec
-- A new value. The lock is SetVariableLock's alone.
UPDATE kernel.variables
SET type_name = @type_name, value = @value, description = @description, is_trusted_only = @is_trusted_only,
    version = version + 1, updated_at = @updated_at
WHERE org_id = @org_id AND id = @id;

-- name: SetVariableLock :exec
UPDATE kernel.variables
SET is_locked = @is_locked, version = version + 1, updated_at = @updated_at
WHERE org_id = @org_id AND id = @id;

-- name: DeleteVariable :exec
DELETE FROM kernel.variables WHERE org_id = @org_id AND id = @id;

-- name: InsertVariableChange :exec
INSERT INTO kernel.variable_changes (org_id, id, project_id, name, environment, action, value, is_locked, changed_at)
VALUES (@org_id, @id, sqlc.narg(project_id), @name, @environment, @action, @value, @is_locked, @changed_at);

-- name: VariableChanges :many
SELECT id, environment, action, value, is_locked, changed_at
FROM kernel.variable_changes
WHERE org_id = @org_id AND name = @name AND project_id IS NOT DISTINCT FROM sqlc.narg(project_id) AND id < @before
ORDER BY id DESC
LIMIT @row_limit;

-- name: TrimVariableChanges :exec
-- Removes the changes of a name at a level beyond the newest kept of them.
DELETE FROM kernel.variable_changes c
WHERE c.org_id = @org_id AND c.name = @name AND c.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)
  AND c.id IN (SELECT o.id FROM kernel.variable_changes o
               WHERE o.org_id = @org_id AND o.name = @name AND o.project_id IS NOT DISTINCT FROM sqlc.narg(project_id)
               ORDER BY o.id DESC OFFSET @keep::int4);
