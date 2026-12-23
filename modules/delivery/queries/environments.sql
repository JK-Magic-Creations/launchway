-- name: EnsureQuotaLock :execrows
-- The lock row of one kind of limit of the Organization, made when it is missing. A row that is there is left as it is, so that a request
-- that only waited for the lock changes nothing.
INSERT INTO delivery.quota_locks (org_id, id, kind) VALUES (@org_id, @id, @kind)
ON CONFLICT (org_id, kind) DO NOTHING;

-- name: LockQuota :one
-- The lock row of one kind of limit of the Organization, locked until the transaction ends: the creations that count against the limit
-- run one after the other.
SELECT kind FROM delivery.quota_locks WHERE org_id = @org_id AND kind = @kind FOR UPDATE;

-- name: CountEnvironments :one
-- How many environments the Organization holds, archived ones included.
SELECT count(*) FROM delivery.environments WHERE org_id = @org_id;

-- name: NextPlace :one
-- The place after the last environment of the Organization.
SELECT (COALESCE(max(place), -1) + 1)::int FROM delivery.environments WHERE org_id = @org_id;

-- name: CreateEnvironment :one
-- A new environment. A name another environment holds, in any case, is refused by the unique index.
INSERT INTO delivery.environments (org_id, id, name, name_key, description, stage, is_stage_guessed, place, change_mode, protection, min_approvals,
    self_approval, emergency_rollback, window_spec, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @description, @stage, @is_stage_guessed, @place, sqlc.narg('change_mode'), @protection, @min_approvals,
    @self_approval, @emergency_rollback, sqlc.narg('window_spec')::jsonb, now(), now())
RETURNING *;

-- name: EnsureEnvironment :one
-- A new environment, unless another holds the name in any case: then no row comes back, and the caller reads the one that is there.
INSERT INTO delivery.environments (org_id, id, name, name_key, description, stage, is_stage_guessed, place, change_mode, protection, min_approvals,
    self_approval, emergency_rollback, window_spec, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @description, @stage, @is_stage_guessed, @place, sqlc.narg('change_mode'), @protection, @min_approvals,
    @self_approval, @emergency_rollback, sqlc.narg('window_spec')::jsonb, now(), now())
ON CONFLICT (org_id, name_key) DO NOTHING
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
SET description = @description, stage = @stage, is_stage_guessed = @is_stage_guessed, change_mode = sqlc.narg('change_mode'), protection = @protection,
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

-- name: EnvironmentsOfStage :many
-- The environments that name a stage, by name, at most the number asked for: the ones a change of the stage touches.
SELECT * FROM delivery.environments WHERE org_id = @org_id AND stage = @stage ORDER BY name_key LIMIT @most::int;

-- name: GetDefaults :one
-- What the Organization sets for all its environments; no row when it set nothing.
SELECT * FROM delivery.defaults WHERE org_id = @org_id;

-- name: SetDefaults :one
-- The defaults of production-like stages, set for the Organization.
INSERT INTO delivery.defaults (org_id, id, change_mode, self_approval, emergency_rollback, version, updated_at)
VALUES (@org_id, @id, @change_mode, @self_approval, @emergency_rollback, 1, now())
ON CONFLICT (org_id) DO UPDATE SET change_mode = EXCLUDED.change_mode, self_approval = EXCLUDED.self_approval, emergency_rollback = EXCLUDED.emergency_rollback, version = delivery.defaults.version + 1, updated_at = now()
RETURNING *;

-- name: EraseDefaults :execrows
-- The Organization's defaults, for its deletion.
DELETE FROM delivery.defaults WHERE org_id = @org_id;

-- name: StagesOfLiveEnvironments :many
-- The tiers that the Organization's environments name, archived environments left out: as many as it defines tiers, at most.
SELECT DISTINCT stage FROM delivery.environments WHERE org_id = @org_id AND NOT is_archived ORDER BY stage;
