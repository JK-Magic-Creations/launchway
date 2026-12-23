-- name: EnsureQuotaLock :execrows
-- The lock row of the limit of toggles of the Organization, made when it is missing. A row that is there is left as it is, so that a request
-- that only waited for the lock changes nothing.
INSERT INTO toggles.quota_locks (org_id, id, kind) VALUES (@org_id, @id, @kind)
ON CONFLICT (org_id, kind) DO NOTHING;

-- name: LockQuota :one
-- The lock row of the limit of toggles of the Organization, locked until the transaction ends: the creations that count against the
-- limit run one after the other.
SELECT kind FROM toggles.quota_locks WHERE org_id = @org_id AND kind = @kind FOR UPDATE;

-- name: LockEnvironmentStates :exec
-- The lock the changes of states in one environment of the Organization take for the rest of their transaction, so that two changes of
-- different toggles in the same environment do not both pass the check of prerequisites on a state the other has not yet kept. The key is
-- made of the Organization and the environment's id.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: InsertToggle :one
-- One toggle of a Project of the Organization.
INSERT INTO toggles.toggles (org_id, id, project_id, key, description, value_type, kind, salt, safe_value, created_by_kind, created_by, created_at, updated_at)
VALUES (@org_id, @id, @project_id, @key, @description, @value_type, @kind, @salt, sqlc.narg('safe_value')::jsonb, @created_by_kind, @created_by, @now::timestamptz, @now::timestamptz)
RETURNING *;

-- name: GetToggleByKey :one
-- The toggle of the Project with the key; no row when there is none.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND project_id = @project_id AND key = @key::text;

-- name: LockToggleByKey :one
-- The toggle of the Project with the key, locked for a change so that two changes of it wait for each other.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND project_id = @project_id AND key = @key::text FOR UPDATE;

-- name: LockToggleByKeyForStateChange :one
-- The toggle of the Project with the key, locked as a change of its state needs it: FOR NO KEY UPDATE, which waits for another change of
-- the same toggle and for an archiving (FOR UPDATE), and does not wait for the key-share locks the check of another state's prerequisites
-- takes on it.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND project_id = @project_id AND key = @key::text FOR NO KEY UPDATE;

-- name: ListProjectToggles :many
-- A page of the toggles of one Project in the order of their keys, after the key given (empty for the first page), the archived ones only
-- when asked for.
SELECT * FROM toggles.toggles
WHERE org_id = @org_id AND project_id = @project_id AND key > @after::text AND (@with_archived::boolean OR NOT is_archived)
ORDER BY key LIMIT @page_size::int;

-- name: ListToggles :many
-- A page of the toggles of the Organization, across its Projects, in the order of their keys and then of their Projects, after the
-- place given (an empty key for the first page), the archived ones only when asked for.
SELECT * FROM toggles.toggles
WHERE org_id = @org_id AND (key, project_id) > (@after_key::text, @after_project::uuid) AND (@with_archived::boolean OR NOT is_archived)
ORDER BY key, project_id LIMIT @page_size::int;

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
-- The toggles of the Project with the keys, archived ones left out: what an evaluation reads.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND project_id = @project_id AND key = ANY(@keys::text[]) AND NOT is_archived;

-- name: TogglesByKeysForKeyShare :many
-- The same as TogglesByKeys, each row locked FOR KEY SHARE until the transaction ends: the check of a state's prerequisites reads them so
-- that an archiving of one of them (FOR UPDATE) waits for the change of state or is seen by it. FOR SHARE would wait for a change of the
-- state of the prerequisite, which holds its row and waits for the environment lock this check already holds: a deadlock.
SELECT * FROM toggles.toggles WHERE org_id = @org_id AND project_id = @project_id AND key = ANY(@keys::text[]) AND NOT is_archived FOR KEY SHARE;

-- name: GetState :one
-- The state of a toggle in an environment, by the environment's id; no row when it has none.
SELECT * FROM toggles.states WHERE org_id = @org_id AND toggle_id = @toggle_id AND environment_id = @environment_id;

-- name: StatesOfToggles :many
-- The states in one environment, by its id, of the toggles with the ids.
SELECT * FROM toggles.states WHERE org_id = @org_id AND environment_id = @environment_id AND toggle_id = ANY(@toggle_ids::uuid[]);

-- name: EnvironmentsWhereToggleIsOn :many
-- The environments, by id, in which the toggle has a state that is on.
SELECT environment_id, environment FROM toggles.states WHERE org_id = @org_id AND toggle_id = @toggle_id AND is_enabled;

-- name: EnvironmentsNamingPrerequisite :many
-- The environments, by id, in which a live toggle of the Project has a state that names the key as a prerequisite, with the key of that
-- toggle. It reads the states of the Organization that name any prerequisite, at most as many as its toggles and environments hold.
SELECT DISTINCT s.environment_id, s.environment, t.key
FROM toggles.states s
JOIN toggles.toggles t ON t.org_id = s.org_id AND t.id = s.toggle_id
WHERE s.org_id = @org_id AND s.prerequisite_keys <> '{}' AND t.project_id = @project_id AND NOT t.is_archived AND @key::text = ANY(s.prerequisite_keys);

-- name: InsertState :one
-- The first state of a toggle in an environment.
INSERT INTO toggles.states (org_id, id, toggle_id, environment_id, environment, is_enabled, prerequisite_keys, body, changed_by_kind, changed_by, updated_at)
VALUES (@org_id, @id, @toggle_id, @environment_id, @environment, @is_enabled, @prerequisite_keys::text[], @body::jsonb, @changed_by_kind, @changed_by, @now::timestamptz)
RETURNING *;

-- name: UpdateState :one
-- Changes a state and counts the change; no row when the state is not at the version.
UPDATE toggles.states
SET body = @body::jsonb, is_enabled = @is_enabled, prerequisite_keys = @prerequisite_keys::text[], environment = @environment::text, version = version + 1,
    changed_by_kind = @changed_by_kind, changed_by = @changed_by, updated_at = @now::timestamptz
WHERE org_id = @org_id AND toggle_id = @toggle_id AND environment_id = @environment_id AND version = @version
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

-- name: EraseQuotaLocks :execrows
-- The lock rows of an Organization, for its deletion, once its toggles are gone.
DELETE FROM toggles.quota_locks WHERE org_id = @org_id::uuid;

-- name: StatesThatCompareVersions :many
-- The stored states of the Organization that have a clause comparing versions, with the key of their toggle.
SELECT t.key, s.environment, s.body FROM toggles.states s
JOIN toggles.toggles t ON t.org_id = s.org_id AND t.id = s.toggle_id
WHERE s.org_id = @org_id AND s.body::text LIKE '%"semver%'
ORDER BY t.key, s.environment LIMIT @row_limit;

-- name: KeepRemovedKey :execrows
-- Keeps that a toggle of the Project with the key was removed; a row that is there already is left as it is.
INSERT INTO toggles.removed_keys (org_id, id, project_id, key) VALUES (@org_id, @id, @project_id, @key)
ON CONFLICT (org_id, project_id, key) DO NOTHING;

-- name: KeyWasRemoved :one
-- Whether a toggle of the Project with the key was ever removed.
SELECT EXISTS (SELECT 1 FROM toggles.removed_keys WHERE org_id = @org_id AND project_id = @project_id AND key = @key::text);

-- name: EraseRemovedKeys :execrows
-- A batch of an Organization's removed keys, for its deletion.
DELETE FROM toggles.removed_keys
WHERE toggles.removed_keys.org_id = @org_id::uuid AND toggles.removed_keys.id IN (
    SELECT k.id FROM toggles.removed_keys k WHERE k.org_id = @org_id::uuid ORDER BY k.id LIMIT @batch::int
);
