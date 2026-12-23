-- name: CreatePipeline :one
-- A new live pipeline. A name another live pipeline holds is refused by the unique index.
INSERT INTO pipelines.pipelines (org_id, id, name, name_key, repository_url, credential_store, credential_key, credential_field,
    default_branch, definition_path, settings, pool_id, repository_id, linked_push_order, secret_refs, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @repository_url, sqlc.narg('credential_store'), sqlc.narg('credential_key'),
    sqlc.narg('credential_field'), @default_branch, @definition_path, @settings::jsonb, sqlc.narg('pool_id'), sqlc.narg('repository_id'), @linked_push_order::bigint, sqlc.narg('secret_refs')::text[], now(), now())
RETURNING *;

-- name: ClearAccessOfRepository :many
-- Takes the credential off every pipeline of the Organization linked to a hosted repository that is going, trashed ones too, and answers
-- which: another repository may be made at the address the credential was named for.
UPDATE pipelines.pipelines SET credential_store = NULL, credential_key = NULL, credential_field = NULL, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND repository_id = @repository_id AND credential_store IS NOT NULL
RETURNING id;

-- name: UnlinkRepository :many
-- Takes the link to a hosted repository off every pipeline of the Organization that has it, trashed ones too, and answers which.
UPDATE pipelines.pipelines SET repository_id = NULL, linked_push_order = NULL, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND repository_id = @repository_id
RETURNING id;

-- name: LiveByKey :one
-- The live pipeline of a name.
SELECT * FROM pipelines.pipelines WHERE org_id = @org_id AND name_key = @name_key AND state = 'live';

-- name: LockPipeline :one
-- The pipeline of an id in a state ('live' or 'trashed'), locked for a change: changes of one pipeline run one after the other, and a
-- restore and a purge of one in the trash do too.
SELECT * FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id AND state = @state::text FOR UPDATE;

-- name: LockPurging :one
-- The pipeline of an id that is being purged, locked: a job that removes it and another one delivered again run one after the other.
SELECT * FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NOT NULL FOR UPDATE;

-- name: TimeOfChange :one
-- The time of the transaction by the clock of the database, which the times of Flights are of too.
SELECT now()::timestamptz AS changed_at FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id;

-- name: UpdatePipeline :one
-- The new values of a live pipeline, at the version that was read; no row when the version moved. What the pipeline reads is allowed from now on
-- when it reads from elsewhere.
UPDATE pipelines.pipelines
SET repository_url = @repository_url, credential_store = sqlc.narg('credential_store'), credential_key = sqlc.narg('credential_key'),
    credential_field = sqlc.narg('credential_field'), default_branch = @default_branch, definition_path = @definition_path,
    settings = @settings::jsonb, pool_id = sqlc.narg('pool_id'), repository_id = sqlc.narg('repository_id'), linked_push_order = @linked_push_order::bigint, secret_refs = sqlc.narg('secret_refs')::text[],
    secret_refs_since = sqlc.narg('secret_refs_since')::jsonb,
    source_set_at = CASE WHEN repository_url = @repository_url AND definition_path = @definition_path AND repository_id IS NOT DISTINCT FROM sqlc.narg('repository_id')
        THEN source_set_at ELSE now() END,
    is_archived = @is_archived, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: TrashPipeline :one
-- A live pipeline moved to the trash, at the version that was read.
UPDATE pipelines.pipelines SET state = 'trashed', trashed_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: RestorePipeline :one
-- A pipeline of the trash made live again. A name another live pipeline holds is refused by the unique index.
UPDATE pipelines.pipelines SET state = 'live', trashed_at = NULL, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NULL
RETURNING *;

-- name: PurgePipeline :execrows
-- A pipeline being purged, removed for good once nothing is left of it.
DELETE FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NOT NULL;

-- name: BeginPurge :execrows
-- A pipeline of the trash marked as being purged: it is no longer listed in the trash, nothing starts on it, and it is read as gone.
UPDATE pipelines.pipelines SET purging_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NULL;

-- name: ReserveSlot :one
-- One more pipeline counted for the Organization, when it holds fewer than most; no row when it holds its limit. The count is moved
-- in the transaction of the creation, so two creations at once cannot both take the last place.
INSERT INTO pipelines.org_counts (org_id, id, held) VALUES (@org_id, @id, 1)
ON CONFLICT (org_id) DO UPDATE SET held = pipelines.org_counts.held + 1
WHERE pipelines.org_counts.held < @most::bigint
RETURNING held;

-- name: ReleaseSlot :execrows
-- One pipeline less counted for the Organization, when a pipeline of its trash is removed for good.
UPDATE pipelines.org_counts SET held = held - 1 WHERE org_id = @org_id AND held > 0;

-- name: EraseCounts :execrows
-- The counts of an Organization (its pipelines and its grants), for its deletion.
WITH grants AS (DELETE FROM pipelines.grant_counts g WHERE g.org_id = @org_id)
DELETE FROM pipelines.org_counts o WHERE o.org_id = @org_id;

-- name: ListLive :many
-- A page of the live pipelines, in name order, after the name of the last one seen (empty for the first page).
SELECT * FROM pipelines.pipelines
WHERE org_id = @org_id AND state = 'live' AND name_key > @after::bytea
ORDER BY name_key
LIMIT @page_size::int;

-- name: ListTrashed :many
-- A page of the trash, in the order of the pipelines' ids, after the id of the last one seen. A pipeline being purged is in it, marked by purging_at.
SELECT * FROM pipelines.pipelines
WHERE org_id = @org_id AND state = 'trashed' AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: EraseBatch :execrows
-- A batch of an Organization's pipelines, live and in the trash, for its deletion.
DELETE FROM pipelines.pipelines
WHERE pipelines.pipelines.org_id = @org_id::uuid AND pipelines.pipelines.id IN (
    SELECT p.id FROM pipelines.pipelines p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: InsertGrant :one
-- A grant of a secret reference, for a use, to a repository or a pipeline; one that exists already is refused by the unique key.
INSERT INTO pipelines.secret_grants (org_id, id, store, key_pattern, field, use, target_kind, target_id, allow_any_pipeline, definition_paths, granted_by_kind, granted_by, created_at)
VALUES (@org_id, @id, @store, @key_pattern, @field, @use, @target_kind, @target_id, @allow_any_pipeline, @definition_paths::text[], @granted_by_kind, @granted_by, now())
RETURNING *;

-- name: ListGrants :many
-- A page of the grants of the Organization in the order of their ids, after the id given (the nil id for the first page).
SELECT * FROM pipelines.secret_grants WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @page_size::int;

-- name: DeleteGrant :one
-- Takes a grant away, and answers it; no row when there is none.
DELETE FROM pipelines.secret_grants WHERE org_id = @org_id AND id = @id RETURNING *;

-- name: DeleteGrantsOfTarget :many
-- Takes away the grants made to a repository or a pipeline, when it is removed for good, and answers them.
DELETE FROM pipelines.secret_grants WHERE org_id = @org_id AND target_kind = @target_kind AND target_id = @target_id RETURNING *;

-- name: ReserveGrantSlot :one
-- One more grant counted for the Organization, when it holds fewer than most; no row when it holds its limit. The count is moved in the
-- transaction of the creation, so two creations at once cannot both take the last place.
INSERT INTO pipelines.grant_counts (org_id, id, held) VALUES (@org_id, @id, 1)
ON CONFLICT (org_id) DO UPDATE SET held = pipelines.grant_counts.held + 1
WHERE pipelines.grant_counts.held < @most::bigint
RETURNING held;

-- name: ReleaseGrantSlots :execrows
-- Fewer grants counted for the Organization: the ones taken away.
UPDATE pipelines.grant_counts SET held = GREATEST(held - @taken::bigint, 0) WHERE org_id = @org_id;

-- name: GrantsFor :many
-- The grants that can cover a pipeline: those to the pipeline and those to the repository it is linked to (the nil id for none).
SELECT * FROM pipelines.secret_grants
WHERE org_id = @org_id AND ((target_kind = 'pipeline' AND target_id = @pipeline_id) OR (target_kind = 'repository' AND target_id = @repository_id));

-- name: EraseGrants :execrows
-- Removes at most batch grants of the Organization, for its deletion.
DELETE FROM pipelines.secret_grants WHERE (org_id, id) IN (SELECT g.org_id, g.id FROM pipelines.secret_grants g WHERE g.org_id = @org_id LIMIT @batch);

-- name: LockPipelineForGrant :one
-- Where the live pipeline of an id reads from, held as it is until the grant to it stands: a pipeline in the trash keeps its grants, which
-- are listed, but is not granted to.
SELECT repository_url, definition_path FROM pipelines.pipelines WHERE org_id = @org_id AND id = @id AND state = 'live' FOR SHARE;

-- name: ListNamedClonePipelines :many
-- The live pipelines of an Organization that name what their repository is cloned with, by id after the one given.
SELECT id, created_at FROM pipelines.pipelines
WHERE org_id = @org_id AND id > @after AND state = 'live' AND credential_store IS NOT NULL
ORDER BY id LIMIT @page_size;

-- name: ListGuardedRefPipelines :many
-- The pipelines of an Organization that are linked to a repository and whose secrets may be used on more refs than its default branch, by id
-- after the one given. An archived one and one in the trash count, because each can be brought back as it was.
SELECT id, repository_id, secret_refs FROM pipelines.pipelines
WHERE org_id = @org_id AND id > @after AND repository_id IS NOT NULL AND cardinality(secret_refs) > 0
ORDER BY id LIMIT @page_size;

-- name: PipelinesOfRepository :many
-- Every pipeline linked to a repository. An archived one and one in the trash are among them, because each can be brought back as it was.
SELECT * FROM pipelines.pipelines WHERE org_id = @org_id AND repository_id = @repository_id::uuid ORDER BY id;

-- name: GrantsAround :many
-- The grants of secrets made to a repository or to a pipeline linked to it.
SELECT * FROM pipelines.secret_grants g
WHERE g.org_id = @org_id AND g.use = 'secret' AND ((g.target_kind = 'repository' AND g.target_id = @repository_id::uuid)
    OR (g.target_kind = 'pipeline' AND g.target_id IN (SELECT p.id FROM pipelines.pipelines p WHERE p.org_id = @org_id AND p.repository_id = @repository_id::uuid)));

-- name: ExistingPipelines :many
-- Which of the ids name a pipeline, in any state: a page of the register asks.
SELECT id FROM pipelines.pipelines WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: PipelinesToPlace :many
-- The pipelines after an id, those in the trash included, locked so that none is removed while it is given a place, at most
-- row_limit.
SELECT id, name, repository_id, (trashed_at IS NOT NULL)::bool AS is_trashed FROM pipelines.pipelines WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @row_limit FOR UPDATE;
