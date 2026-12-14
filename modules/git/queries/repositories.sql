-- name: CreateRepository :one
-- A new live repository. A name another live repository holds is refused by the unique index.
-- No row when the Git server is not one of the Organization's.
INSERT INTO git.repositories (org_id, id, name, name_key, visibility, default_branch, git_server_id, created_at, updated_at)
SELECT s.org_id, @id, @name, @name_key, @visibility, @default_branch, s.id, now(), now()
FROM git.servers s WHERE s.org_id = @org_id AND s.id = @git_server_id
RETURNING *;

-- name: LiveByKey :one
-- The live repository of a name.
SELECT * FROM git.repositories WHERE org_id = @org_id AND name_key = @name_key AND state = 'live';

-- name: LiveByAlias :one
-- The live repository an old name leads to.
SELECT r.* FROM git.aliases a
JOIN git.repositories r ON r.org_id = a.org_id AND r.id = a.repository_id
WHERE a.org_id = @org_id AND a.name_key = @name_key AND r.state = 'live';

-- name: LockLive :one
-- The live repository of an id, locked for a change: changes of one repository run one after the other.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'live' FOR UPDATE;

-- name: LockTrashed :one
-- The repository of an id in the trash, locked, so a restore and a purge of it run one after the other.
SELECT * FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'trashed' FOR UPDATE;

-- name: UpdateRepository :one
-- The new values of a live repository, at the version that was read; no row when the version moved.
UPDATE git.repositories
SET name = @name, name_key = @name_key, visibility = @visibility, default_branch = @default_branch, is_archived = @is_archived,
    version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: TrashRepository :one
-- A live repository moved to the trash, at the version that was read.
UPDATE git.repositories SET state = 'trashed', trashed_at = now(), version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'live' AND version = @version
RETURNING *;

-- name: RestoreRepository :one
-- A repository of the trash made live again under a name. A name another live repository holds is refused by the unique index.
UPDATE git.repositories
SET state = 'live', trashed_at = NULL, name = @name, name_key = @name_key, version = version + 1, updated_at = now()
WHERE org_id = @org_id AND id = @id AND state = 'trashed'
RETURNING *;

-- name: PurgeRepository :execrows
-- A repository of the trash removed for good; its old names go with it.
DELETE FROM git.repositories WHERE org_id = @org_id AND id = @id AND state = 'trashed';

-- name: AddAlias :exec
-- An old name of a repository of the Organization: no row when there is no such repository. A name that was an old name of
-- another repository now leads to this one.
INSERT INTO git.aliases (org_id, id, repository_id, name_key, created_at)
SELECT r.org_id, @id, r.id, @name_key, now() FROM git.repositories r WHERE r.org_id = @org_id AND r.id = @repository_id
ON CONFLICT (org_id, name_key) DO UPDATE SET repository_id = excluded.repository_id, created_at = excluded.created_at;

-- name: DropAlias :execrows
-- A name a repository takes stops being an old name of any repository.
DELETE FROM git.aliases WHERE org_id = @org_id AND name_key = @name_key;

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
WHERE org_id = @org_id AND state = 'trashed' AND id > @after::uuid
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
