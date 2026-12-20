-- name: LockQuota :one
-- The lock row of one kind of limit of the Organization, made when it is missing and locked until the transaction ends: the creations
-- that count against the limit run one after the other.
INSERT INTO delivery.quota_locks (org_id, id, kind) VALUES (@org_id, @id, @kind)
ON CONFLICT (org_id, kind) DO UPDATE SET kind = EXCLUDED.kind
RETURNING kind;

-- name: CountEnvironments :one
-- How many environments the Organization holds, archived ones included.
SELECT count(*) FROM delivery.environments WHERE org_id = @org_id;

-- name: NextPlace :one
-- The place after the last environment of the Organization.
SELECT (COALESCE(max(place), -1) + 1)::int FROM delivery.environments WHERE org_id = @org_id;

-- name: CreateEnvironment :one
-- A new environment. A name another environment holds, in any case, is refused by the unique index.
INSERT INTO delivery.environments (org_id, id, name, name_key, description, stage, place, change_mode, protection, min_approvals,
    self_approval, emergency_rollback, window_spec, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @description, @stage, @place, sqlc.narg('change_mode'), @protection, @min_approvals,
    @self_approval, @emergency_rollback, sqlc.narg('window_spec')::jsonb, now(), now())
RETURNING *;

-- name: EnvironmentByKey :one
-- The environment of a name.
SELECT * FROM delivery.environments WHERE org_id = @org_id AND name_key = @name_key;

-- name: LockEnvironment :one
-- The environment of an id, locked for a change: changes of one environment run one after the other.
SELECT * FROM delivery.environments WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: UpdateEnvironment :one
-- The new values of an environment, at the version that was read; no row when the version moved.
UPDATE delivery.environments
SET description = @description, stage = @stage, change_mode = sqlc.narg('change_mode'), protection = @protection,
    min_approvals = @min_approvals, self_approval = @self_approval, emergency_rollback = @emergency_rollback,
    window_spec = sqlc.narg('window_spec')::jsonb, is_archived = @is_archived, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: SetPlace :execrows
-- The place of an environment in the order, with no change of its version: the order is the Organization's, not the environment's.
UPDATE delivery.environments SET place = @place WHERE org_id = @org_id AND id = @id;

-- name: DeleteEnvironment :execrows
-- An archived environment removed for good, with its freezes.
DELETE FROM delivery.environments WHERE org_id = @org_id AND id = @id AND is_archived;

-- name: ListEnvironments :many
-- A page of the environments in promotion order, after the place and name key of the last one seen.
SELECT * FROM delivery.environments
WHERE org_id = @org_id AND (place, name_key) > (@after_place::int, @after_key::bytea)
ORDER BY place, name_key
LIMIT @page_size::int;

-- name: AllEnvironments :many
-- Every environment of the Organization in promotion order, for a change of the order; the limit is the Organization's setting.
SELECT * FROM delivery.environments WHERE org_id = @org_id ORDER BY place, name_key LIMIT @most::int;

-- name: CountEnvironmentsOfStage :one
-- How many environments name a stage.
SELECT count(*) FROM delivery.environments WHERE org_id = @org_id AND stage = @stage;

-- name: EraseEnvironments :execrows
-- A batch of an Organization's environments, for its deletion; their freezes go with them.
DELETE FROM delivery.environments
WHERE delivery.environments.org_id = @org_id::uuid AND delivery.environments.id IN (
    SELECT e.id FROM delivery.environments e WHERE e.org_id = @org_id::uuid ORDER BY e.id LIMIT @batch::int
);

-- name: EnvironmentByID :one
-- The environment of an id.
SELECT * FROM delivery.environments WHERE org_id = @org_id AND id = @id;
