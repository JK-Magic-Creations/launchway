-- name: AskToPassRules :exec
-- Why a merge past the rules is asked for, kept before Git is asked.
UPDATE git.pull_requests SET merge_reason_sealed = @merge_reason_sealed WHERE org_id = @org_id AND id = @id;

-- name: LandPullRequest :one
-- A pull request that Git merged; no row when it is merged already.
UPDATE git.pull_requests SET state = 'merged', is_draft = false, merge_commit = @merge_commit, merge_method = @merge_method, merged_by = @merged_by::uuid, merged_at = @now::timestamptz,
    merge_bypassed = @merge_bypassed::text[], closed_by = NULL, closed_at = NULL, version = version + 1, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND state <> 'merged'
RETURNING *;

-- name: OtherPullsOfBranch :one
-- The number of a live pull request, but one, that comes from a branch or goes to it; no row when there is none.
SELECT p.number FROM (
    (SELECT s.number FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = @branch::text AND s.state IN ('open', 'queued') AND s.id <> @id::uuid LIMIT 1)
    UNION ALL
    (SELECT t.number FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = @branch::text AND t.state IN ('open', 'queued') AND t.id <> @id::uuid LIMIT 1)
) p LIMIT 1;

-- name: MergeSettingsOf :one
-- How a repository merges; no row when nobody chose.
SELECT * FROM git.merge_settings WHERE org_id = @org_id AND repository_id = @repository_id;

-- name: SetMergeSettings :one
-- How a repository merges, chosen.
INSERT INTO git.merge_settings (org_id, id, repository_id, methods, default_method, is_source_deleted, merge_template, squash_template, updated_at)
VALUES (@org_id, @id, @repository_id, @methods::text[], @default_method, @is_source_deleted, @merge_template, @squash_template, @now::timestamptz)
ON CONFLICT (org_id, repository_id) DO UPDATE SET methods = EXCLUDED.methods, default_method = EXCLUDED.default_method, is_source_deleted = EXCLUDED.is_source_deleted,
    merge_template = EXCLUDED.merge_template, squash_template = EXCLUDED.squash_template, updated_at = EXCLUDED.updated_at
RETURNING *;

-- name: NoteCheckedCommit :exec
-- The row that stands for the results of a commit, made if it is not there. What locks it (LockCheckedCommit) makes it first.
INSERT INTO git.checked_commits (org_id, id, repository_id, commit_id, created_at) VALUES (@org_id, @id, @repository_id, @commit_id, @now::timestamptz)
ON CONFLICT (org_id, repository_id, commit_id) DO NOTHING;

-- name: LockCheckedCommit :one
-- The lock of the results of a commit. The results are read by a statement of its own after it, so that they are as the last holder left them.
SELECT id FROM git.checked_commits WHERE org_id = @org_id AND repository_id = @repository_id AND commit_id = @commit_id FOR UPDATE;

-- name: TakeCheck :execrows
-- A result for a commit, taken unless a later one is held: of the same source, an earlier run never replaces a later one; of another
-- source with the same name, the one that started last stands.
INSERT INTO git.checks AS c (org_id, id, repository_id, commit_id, name, state, source, source_id, flight, run, event, reason, summary, started_at, ended_at, updated_at)
VALUES (@org_id, @id, @repository_id, @commit_id, @name, @state, @source, @source_id, sqlc.narg('flight')::uuid, @run, @event, @reason, @summary, @started_at, sqlc.narg('ended_at')::timestamptz, @now::timestamptz)
ON CONFLICT (org_id, repository_id, commit_id, name) DO UPDATE SET state = EXCLUDED.state, source = EXCLUDED.source, source_id = EXCLUDED.source_id, flight = EXCLUDED.flight,
    run = EXCLUDED.run, event = EXCLUDED.event, reason = EXCLUDED.reason, summary = EXCLUDED.summary, started_at = EXCLUDED.started_at, ended_at = EXCLUDED.ended_at,
    updated_at = EXCLUDED.updated_at
WHERE (c.source_id = EXCLUDED.source_id AND c.run <= EXCLUDED.run) OR (c.source_id <> EXCLUDED.source_id AND c.started_at < EXCLUDED.started_at);

-- name: ChecksOfCommit :many
-- The results of a commit, in the order of their names.
SELECT * FROM git.checks WHERE org_id = @org_id AND repository_id = @repository_id AND commit_id = @commit_id ORDER BY name LIMIT @cap::int;

-- name: EraseChecksOfRepository :execrows
-- A batch of the results of one repository, for its purge.
DELETE FROM git.checks
WHERE git.checks.org_id = @org_id::uuid AND git.checks.id IN (
    SELECT c.id FROM git.checks c WHERE c.org_id = @org_id::uuid AND c.repository_id = @repository_id::uuid ORDER BY c.commit_id, c.name LIMIT @batch::int
);

-- name: EraseCheckedCommitsOfRepository :execrows
-- A batch of the commits of one repository that had results, for its purge.
DELETE FROM git.checked_commits
WHERE git.checked_commits.org_id = @org_id::uuid AND git.checked_commits.id IN (
    SELECT c.id FROM git.checked_commits c WHERE c.org_id = @org_id::uuid AND c.repository_id = @repository_id::uuid ORDER BY c.commit_id LIMIT @batch::int
);

-- name: EraseChecks :execrows
-- A batch of an Organization's results, for its deletion.
DELETE FROM git.checks
WHERE git.checks.org_id = @org_id::uuid AND git.checks.id IN (
    SELECT c.id FROM git.checks c WHERE c.org_id = @org_id::uuid ORDER BY c.id LIMIT @batch::int
);

-- name: EraseCheckedCommits :execrows
-- A batch of an Organization's commits that had results, for its deletion.
DELETE FROM git.checked_commits
WHERE git.checked_commits.org_id = @org_id::uuid AND git.checked_commits.id IN (
    SELECT c.id FROM git.checked_commits c WHERE c.org_id = @org_id::uuid ORDER BY c.id LIMIT @batch::int
);

-- name: EraseMergeSettings :execrows
-- A batch of the settings of an Organization's repositories, for its deletion.
DELETE FROM git.merge_settings
WHERE git.merge_settings.org_id = @org_id::uuid AND git.merge_settings.id IN (
    SELECT s.id FROM git.merge_settings s WHERE s.org_id = @org_id::uuid ORDER BY s.id LIMIT @batch::int
);
