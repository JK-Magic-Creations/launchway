-- name: GetRepository :one
-- The repository of the Organization with the name; no row when there is none.
SELECT id FROM registry.repositories WHERE org_id = @org_id AND name = @name::text;

-- name: LockRepository :one
-- The repository's row, locked until the transaction ends: the changes of its tags and manifests run one after the other. It does not
-- wait for the key-share locks that rows naming the repository take.
SELECT id FROM registry.repositories WHERE org_id = @org_id AND id = @id FOR NO KEY UPDATE;

-- name: CountRepositories :one
-- How many repositories the Organization has.
SELECT count(*) FROM registry.repositories WHERE org_id = @org_id;

-- name: InsertRepository :execrows
-- A repository of a name that has none.
INSERT INTO registry.repositories (org_id, id, name, created_by_kind, created_by, created_at)
VALUES (@org_id, @id, @name::text, @created_by_kind, @created_by, @now::timestamptz)
ON CONFLICT (org_id, name) DO NOTHING;

-- name: CountPull :exec
-- One more pull of the repository on the day.
INSERT INTO registry.pull_counts (org_id, id, repository_id, counted_on, pulls)
VALUES (@org_id, @id, @repository_id, @counted_on::date, 1)
ON CONFLICT (org_id, repository_id, counted_on) DO UPDATE SET pulls = registry.pull_counts.pulls + 1;

-- name: PullsOn :one
-- How many pulls of the repository the day has counted.
SELECT pulls FROM registry.pull_counts WHERE org_id = @org_id AND repository_id = @repository_id AND counted_on = @counted_on::date;
