-- name: InsertToggle :one
-- One toggle of the Organization.
INSERT INTO toggles.toggles (org_id, id, key, description, value_type, kind, salt, safe_value, created_by_kind, created_by, created_at, updated_at)
VALUES (@org_id, @id, @key, @description, @value_type, @kind, @salt, sqlc.narg('safe_value')::jsonb, @created_by_kind, @created_by, @now::timestamptz, @now::timestamptz)
RETURNING *;

-- name: GetToggleByKey :one
-- The toggle of the Organization with the key; no row when there is none.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND key = @key::text;

-- name: LockToggleByKey :one
-- The toggle with the key, locked for a change so that two changes of it wait for each other.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND key = @key::text FOR UPDATE;

-- name: ListToggles :many
-- A page of the toggles of the Organization in the order of their keys, after the key given (empty for the first page), the archived ones
-- only when asked for.
SELECT * FROM toggles.toggles
WHERE org_id = @org_id AND key > @after::text AND (@with_archived::boolean OR NOT is_archived)
ORDER BY key LIMIT @page_size::int;

-- name: CountToggles :one
SELECT count(*) FROM toggles.toggles WHERE org_id = @org_id;

-- name: UpdateToggle :one
-- Changes what a toggle says of itself and counts the change; no row when the toggle is not at the version.
UPDATE toggles.toggles
SET description = @description, is_archived = @is_archived, version = version + 1, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: DeleteToggle :one
-- Takes a toggle away, and answers it; no row when there is none.
DELETE FROM toggles.toggles WHERE org_id = @org_id AND id = @id RETURNING *;

-- name: DeleteStatesOfToggle :execrows
-- Takes away the states of a toggle in every environment.
DELETE FROM toggles.states WHERE org_id = @org_id AND toggle_id = @toggle_id;

-- name: TogglesByKeys :many
-- The toggles of the Organization with the keys, archived ones left out: what an evaluation reads.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND key = ANY(@keys::text[]) AND NOT is_archived;

-- name: GetState :one
-- The state of a toggle in an environment; no row when it has none.
SELECT * FROM toggles.states WHERE org_id = @org_id AND toggle_id = @toggle_id AND environment = @environment::text;

-- name: StatesOfToggles :many
-- The states in one environment of the toggles with the ids.
SELECT * FROM toggles.states WHERE org_id = @org_id AND environment = @environment::text AND toggle_id = ANY(@toggle_ids::uuid[]);

-- name: InsertState :one
-- The first state of a toggle in an environment.
INSERT INTO toggles.states (org_id, id, toggle_id, environment, body, changed_by_kind, changed_by, updated_at)
VALUES (@org_id, @id, @toggle_id, @environment, @body::jsonb, @changed_by_kind, @changed_by, @now::timestamptz)
RETURNING *;

-- name: UpdateState :one
-- Changes a state and counts the change; no row when the state is not at the version.
UPDATE toggles.states
SET body = @body::jsonb, version = version + 1, changed_by_kind = @changed_by_kind, changed_by = @changed_by, updated_at = @now::timestamptz
WHERE org_id = @org_id AND toggle_id = @toggle_id AND environment = @environment::text AND version = @version
RETURNING *;

-- name: EraseStates :execrows
-- A batch of an Organization's states, for its deletion.
DELETE FROM toggles.states
WHERE toggles.states.org_id = @org_id::uuid AND toggles.states.id IN (
    SELECT s.id FROM toggles.states s WHERE s.org_id = @org_id::uuid ORDER BY s.id LIMIT @batch::int
);

-- name: EraseToggles :execrows
-- A batch of an Organization's toggles, for its deletion, once its states are gone.
DELETE FROM toggles.toggles
WHERE toggles.toggles.org_id = @org_id::uuid AND toggles.toggles.id IN (
    SELECT t.id FROM toggles.toggles t WHERE t.org_id = @org_id::uuid ORDER BY t.id LIMIT @batch::int
);
