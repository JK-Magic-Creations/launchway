-- name: TakePullNumber :one
-- The next pull request number of a repository, and the counter moved past it; the counter is made on first use.
INSERT INTO git.pull_counters (org_id, id, repository_id, next_number) VALUES (@org_id, @id, @repository_id, 2)
ON CONFLICT (org_id, repository_id) DO UPDATE SET next_number = git.pull_counters.next_number + 1
RETURNING next_number - 1 AS number;

-- name: InsertPullRequest :one
-- A new pull request, open or a draft.
INSERT INTO git.pull_requests (org_id, id, repository_id, number, is_draft, title, body_sealed, source_branch, target_branch, head, base, merge_base,
    author_actor_kind, author_principal, author_on_behalf_of, reverts_number, created_at, updated_at)
VALUES (@org_id, @id, @repository_id, @number, @is_draft, @title, @body_sealed, @source_branch, @target_branch, @head, @base, @merge_base,
    @author_actor_kind, @author_principal, @author_on_behalf_of, @reverts_number, @now, @now)
RETURNING *;

-- name: GetPullRequest :one
-- A pull request of a repository by its number, read and not locked.
SELECT * FROM git.pull_requests WHERE org_id = @org_id AND repository_id = @repository_id AND number = @number;

-- name: InsertPullRevision :exec
-- A revision of a pull request.
INSERT INTO git.pull_revisions (org_id, id, pull_request_id, seq, head, base, is_forced, actor_kind, actor, created_at)
VALUES (@org_id, @id, @pull_request_id, @seq, @head, @base, @is_forced, @actor_kind, @actor, @now);

-- name: LockPullRequest :one
-- A pull request of a repository by its number, locked for a change: changes of one pull request run one after the other.
SELECT * FROM git.pull_requests WHERE org_id = @org_id AND repository_id = @repository_id AND number = @number FOR UPDATE;

-- name: OpenPullBetween :one
-- The number of a pull request that is still open (or queued) between the two branches of a repository; no row when there is none.
SELECT number FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND source_branch = @source_branch AND target_branch = @target_branch AND state IN ('open', 'queued')
LIMIT 1;

-- name: ListPullRequests :many
-- A page of the pull requests of a repository, newest first, narrowed by what is given (an empty text or a nil id narrows nothing). A title
-- is found by its text in any case, as a plain substring; a number after the cursor is the last one of the page before.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id
  AND (@state::text = '' OR state = @state::text)
  AND (@author::uuid = '00000000-0000-0000-0000-000000000000'::uuid OR author_principal = @author::uuid)
  AND (@source_branch::text = '' OR source_branch = @source_branch::text)
  AND (@target_branch::text = '' OR target_branch = @target_branch::text)
  AND (@title_text::text = '' OR position(lower(@title_text::text) in lower(title)) > 0)
  AND (@after::int = 0 OR number < @after::int)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: UpdatePullRequestText :one
-- A new title and description of a pull request, at the version that was read; no row when the version moved.
UPDATE git.pull_requests SET title = @title, body_sealed = @body_sealed, version = version + 1, updated_at = @now
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: SetPullRequestState :one
-- The state and draft mark of a pull request, at the version that was read; no row when the version moved. The closing is kept
-- with the one who closed it, and cleared when it is reopened.
UPDATE git.pull_requests SET state = @state, is_draft = @is_draft, closed_by = @closed_by, closed_at = @closed_at, version = version + 1, updated_at = @now
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: ListPullRevisions :many
-- The revisions of a pull request, oldest first.
SELECT * FROM git.pull_revisions WHERE org_id = @org_id AND pull_request_id = @pull_request_id ORDER BY seq;

-- name: LockLiveRepositoryPullsOnBranch :many
-- The pull requests of a repository that are open or queued and have the branch as their source or their target, locked: a push moves
-- their head or base, one change after another.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND state IN ('open', 'queued') AND (source_branch = @branch OR target_branch = @branch)
ORDER BY number
FOR UPDATE;

-- name: AdvancePullRequest :exec
-- A pull request moved to the head, base and merge base a push left, with one revision more.
UPDATE git.pull_requests SET head = @head, base = @base, merge_base = @merge_base, revision_count = revision_count + 1, version = version + 1, updated_at = @now
WHERE org_id = @org_id AND id = @id;
