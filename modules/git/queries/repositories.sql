-- name: CreateRepository :one
-- A new live repository. A name another live repository holds is refused by the unique index.
-- No row when the Git server is not one of the Organization's.
INSERT INTO git.repositories (org_id, id, name, name_key, visibility, default_branch, git_server_id, created_at, updated_at)
SELECT s.org_id, @id, @name, @name_key, @visibility, @default_branch, s.id, now(), now()
FROM git.servers s WHERE s.org_id = @org_id AND s.id = @git_server_id
RETURNING *;

-- name: RepositoryExists :one
-- The repository of an id, live or in the trash, without locking it; no row means it is gone.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id;

-- name: LiveByKey :one
-- The live repository of a name.
SELECT * FROM git.repositories WHERE org_id = @org_id AND name_key = @name_key AND state = 'live';

-- name: LiveByAlias :one
-- The live repository an old name leads to, when the old name was made after the cutoff (the end of old names made before it).
SELECT r.* FROM git.aliases a
JOIN git.repositories r ON r.org_id = a.org_id AND r.id = a.repository_id
WHERE a.org_id = @org_id AND a.name_key = @name_key AND a.created_at > @cutoff::timestamptz AND r.state = 'live';

-- name: AliasByKey :one
-- The old name of a key, with the name the repository it leads to has now, whatever the repository's state.
SELECT a.id, a.repository_id, a.created_at, r.name AS repository_name FROM git.aliases a
JOIN git.repositories r ON r.org_id = a.org_id AND r.id = a.repository_id
WHERE a.org_id = @org_id AND a.name_key = @name_key;

-- name: DeleteAlias :execrows
-- An old name ends.
DELETE FROM git.aliases WHERE org_id = @org_id AND id = @id;

-- name: ReleaseAlias :execrows
-- An old name of one repository ends; no row when the name is not an old name of that repository.
DELETE FROM git.aliases WHERE org_id = @org_id AND repository_id = @repository_id AND name_key = @name_key;

-- name: LiveByID :one
-- The live repository of an id, read and not locked.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'live';

-- name: LockLive :one
-- The live repository of an id, locked for a change: changes of one repository run one after the other.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'live' FOR UPDATE;

-- name: LockTrashed :one
-- The repository of an id in the trash, locked, so a restore and a purge of it run one after the other.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NULL FOR UPDATE;

-- name: UpdateRepository :one
-- The new values of a live repository, at the version that was read; no row when the version moved. An opened default branch is restricted
-- again when another branch becomes the default one: it was opened for the branch it was then.
UPDATE git.repositories
SET name = @name, name_key = @name_key, visibility = @visibility, default_branch = @default_branch, is_archived = @is_archived,
    default_push_opened_at = CASE WHEN default_branch = @default_branch THEN default_push_opened_at END,
    default_branch_set_at = CASE WHEN default_branch = @default_branch THEN default_branch_set_at ELSE now() END,
    version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: TrashRepository :one
-- A live repository moved to the trash, at the version that was read.
UPDATE git.repositories SET state = 'trashed', trashed_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: RestoreRepository :one
-- A repository of the trash made live again under a name, and private: whatever it was shown as before, it is not shown again
-- without the change of visibility, which has its own permission. A name another live repository holds is refused by the unique index.
UPDATE git.repositories
SET state = 'live', trashed_at = NULL, name = @name, name_key = @name_key, visibility = 'private', version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NULL
RETURNING *;

-- name: BeginPurge :one
-- A repository of the trash that is being purged: it cannot be restored or listed, and stays until its pull requests are erased.
UPDATE git.repositories SET purging_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NULL
RETURNING *;

-- name: LockPurging :one
-- A repository that is being purged, locked, for the next step of its purge.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NOT NULL FOR UPDATE;

-- name: PurgeRepository :execrows
-- A repository that is being purged, removed for good; its old names go with it.
DELETE FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'trashed' AND purging_at IS NOT NULL;

-- name: AddAlias :exec
-- An old name of a repository of the Organization, made at a time: no row when there is no such repository. An old name of
-- another repository is never taken over here: the unique index refuses it.
INSERT INTO git.aliases (org_id, id, repository_id, name_key, created_at)
SELECT r.org_id, @id, r.id, @name_key, @at::timestamptz FROM git.repositories r WHERE r.org_id = @org_id AND r.id = @repository_id;

-- name: ListLive :many
-- A page of the live repositories, in name order, after the name of the last one seen (empty for the first page).
SELECT * FROM git.repositories
WHERE org_id = @org_id AND state = 'live' AND name_key > @after::bytea
ORDER BY name_key
LIMIT @page_size::int;

-- name: SearchLive :many
-- A page of the live repositories whose names start with a prefix, in name order: the keys between lo, included, and hi,
-- excluded, after the name of the last one seen.
SELECT * FROM git.repositories
WHERE org_id = @org_id AND state = 'live' AND name_key >= @lo::bytea AND name_key < @hi::bytea AND name_key > @after::bytea
ORDER BY name_key
LIMIT @page_size::int;

-- name: ListTrashed :many
-- A page of the trash, in the order of the repositories' ids, after the id of the last one seen.
SELECT * FROM git.repositories
WHERE org_id = @org_id AND state = 'trashed' AND purging_at IS NULL AND id > @after::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: EraseAliases :execrows
-- A batch of an Organization's old names, for its deletion.
DELETE FROM git.aliases
WHERE git.aliases.org_id = @org_id::uuid AND git.aliases.id IN (
    SELECT a.id FROM git.aliases a WHERE a.org_id = @org_id::uuid ORDER BY a.id LIMIT @batch::int
);

-- name: EraseRepositories :execrows
-- A batch of an Organization's repositories, live and in the trash, for its deletion.
DELETE FROM git.repositories
WHERE git.repositories.org_id = @org_id::uuid AND git.repositories.id IN (
    SELECT r.id FROM git.repositories r WHERE r.org_id = @org_id::uuid ORDER BY r.id LIMIT @batch::int
);

-- name: ReconcilePage :many
-- A page of the repositories of the Organization, live or in the trash, that live on the platform's Git server, after an id, in id order.
SELECT r.id, r.default_branch
FROM git.repositories r JOIN git.servers s ON s.org_id = r.org_id AND s.id = r.git_server_id
WHERE r.org_id = @org_id AND s.run_by = 'platform' AND r.id > @after
ORDER BY r.id
LIMIT @page_size;

-- name: RepositoryStatesOf :many
-- The state (live or trashed) of each of the given repositories of an Organization; an id that is gone has no row.
SELECT id, state FROM git.repositories WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: ErasePushCounters :execrows
-- The push number of an Organization, for its deletion.
DELETE FROM git.push_counters WHERE org_id = @org_id::uuid;

-- name: NextPushOrder :one
-- The number of the next push of the Organization, taken on its one row, which the push's transaction holds until it ends, and when that
-- transaction began, by the clock of the database.
INSERT INTO git.push_counters (org_id, id, last_order) VALUES (@org_id, @id, 1)
ON CONFLICT (org_id) DO UPDATE SET last_order = git.push_counters.last_order + 1
RETURNING last_order, now()::timestamptz AS recorded_at;

-- name: PlatformRepositoriesBefore :many
-- A page of the repositories of the Organization, live or in the trash, that live on the platform's Git server and were made before
-- a time, after an id, in id order: what the start's check looks for on disk. A repository made after the check began is not its
-- business: its directory is made by its own job.
SELECT r.id
FROM git.repositories r JOIN git.servers s ON s.org_id = r.org_id AND s.id = r.git_server_id
WHERE r.org_id = @org_id AND s.run_by = 'platform' AND r.created_at < @before AND r.id > @after
ORDER BY r.id
LIMIT @page_size;

-- name: InsertCommitIntent :exec
-- A commit that was decided, before Git is asked for it.
INSERT INTO git.commit_intents (org_id, id, repository_id, branch, old_commit, new_commit, way, actor_kind, actor, bypassed, is_pull_asked, created_at, pull_request_id, merge_method, merge_head, drop_branch)
VALUES (@org_id, @id, @repository_id, @branch, @old_commit, @new_commit, @way, @actor_kind, @actor, @bypassed, @is_pull_asked, @created_at,
    sqlc.narg('pull_request_id')::uuid, sqlc.narg('merge_method')::text, sqlc.narg('merge_head')::text, sqlc.narg('drop_branch')::text);

-- name: GetCommitIntent :one
-- An intent by its id, read and not locked.
SELECT * FROM git.commit_intents WHERE org_id = @org_id AND id = @id;

-- name: LockCommitMove :many
-- Every intent of the move that the intent of an id is for (the same branch from the same commit to the same commit), locked in the order of
-- their ids: two requests that made one commit each wrote one, and the units that end them run one after the other.
SELECT * FROM git.commit_intents
WHERE commit_intents.org_id = @org_id AND (commit_intents.repository_id, commit_intents.branch, commit_intents.old_commit, commit_intents.new_commit) = (
    SELECT mine.repository_id, mine.branch, mine.old_commit, mine.new_commit FROM git.commit_intents mine WHERE mine.org_id = @org_id AND mine.id = @id)
ORDER BY commit_intents.id
FOR UPDATE;

-- name: MarkCommitRecorded :exec
-- An intent that is recorded stays until its job has looked, so that who only finds the commit on the branch finds that it is recorded.
UPDATE git.commit_intents SET recorded_at = @recorded_at::timestamptz WHERE org_id = @org_id AND id = @id;

-- name: DeleteCommitIntent :exec
-- An intent that is done with.
DELETE FROM git.commit_intents WHERE org_id = @org_id AND id = @id;

-- name: CommitIntentOf :one
-- The id of a commit of a branch that is not recorded yet; no row when it was recorded.
SELECT id FROM git.commit_intents
WHERE org_id = @org_id AND repository_id = @repository_id AND branch = @branch AND new_commit = @new_commit AND recorded_at IS NULL
ORDER BY id LIMIT 1;

-- name: EraseCommitIntents :execrows
-- The commits of an Organization that are not recorded, for its deletion: there are few, as each lives for minutes.
DELETE FROM git.commit_intents WHERE org_id = @org_id::uuid;

-- name: SetDefaultPush :one
-- Who may push to the default branch of a live repository, at the version that was read; no row when the version moved.
UPDATE git.repositories SET default_push_opened_at = @default_push_opened_at, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: StorageWanted :exec
-- The repository is asked to be made: preparing from now, whatever it was.
INSERT INTO git.repository_storage (org_id, id, state, reason, changed_at)
VALUES (@org_id, @repository_id::uuid, 'preparing', '', @at)
ON CONFLICT (org_id, id) DO UPDATE SET state = 'preparing', reason = '', changed_at = EXCLUDED.changed_at;

-- name: StorageFailed :exec
UPDATE git.repository_storage SET state = 'failed', reason = @reason, changed_at = @at
WHERE org_id = @org_id AND id = @repository_id::uuid;

-- name: StorageMade :exec
DELETE FROM git.repository_storage WHERE org_id = @org_id AND id = @repository_id::uuid;

-- name: StorageOf :many
-- The rows of the repositories named: one with no row is made.
SELECT id AS repository_id, state, reason, changed_at FROM git.repository_storage WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: StorageMadeOf :exec
-- The rows of the repositories named that are on disk after all.
DELETE FROM git.repository_storage WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: StorageWaiting :many
-- A page of the repositories that are waited for, by id.
SELECT id FROM git.repository_storage WHERE org_id = @org_id AND id > @after::uuid ORDER BY id LIMIT @page_size;

-- name: RepositoriesToPlace :many
-- The repositories after an id, those in the trash included, locked so that none is removed while it is given a place, at most
-- row_limit.
SELECT id, name, visibility, state FROM git.repositories WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @row_limit FOR UPDATE;

-- name: ExistingRepositories :many
-- Which of the ids name a repository, in any state: a page of the register asks.
SELECT id FROM git.repositories WHERE org_id = @org_id AND id = ANY(@ids::uuid[]);

-- name: CountPublicRepositories :one
-- How many live repositories of the Organization anyone may read.
SELECT count(*) FROM git.repositories WHERE org_id = @org_id AND visibility = 'public' AND state = 'live';

-- name: CountRepositoriesMade :one
-- How many live repositories the Organization holds, and how many it made in the last minute, whatever became of them.
SELECT count(*) FILTER (WHERE state = 'live') AS live,
       count(*) FILTER (WHERE created_at > now() - interval '1 minute') AS last_minute
FROM git.repositories WHERE org_id = @org_id;
