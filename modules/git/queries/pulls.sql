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
INSERT INTO git.pull_revisions (org_id, id, repository_id, pull_request_id, seq, head, base, is_forced, actor_kind, actor, created_at)
VALUES (@org_id, @id, @repository_id, @pull_request_id, @seq, @head, @base, @is_forced, @actor_kind, @actor, @now);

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
-- A page of the revisions of a pull request, oldest first; a sequence number after the cursor is the last one of the page before.
SELECT * FROM git.pull_revisions WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND seq > @after::int ORDER BY seq LIMIT @page_size::int;

-- name: GetPullRevision :one
-- One revision of a pull request by its sequence number.
SELECT * FROM git.pull_revisions WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND seq = @seq;

-- name: AdvancePullsOnBranch :many
-- What a push to a branch does to every live pull request of the repository that has it as source or target, in one statement and with no
-- Git process: each is moved to the new tip, and the statement answers the pull requests it moved with the number of their new revision,
-- for InsertPendingPullRevisions. A pull request already at the tip is left alone.
UPDATE git.pull_requests AS p SET
    head = CASE WHEN p.source_branch = @branch THEN @new_id::text ELSE p.head END,
    base = CASE WHEN p.target_branch = @branch THEN @new_id::text ELSE p.base END,
    revision_count = p.revision_count + 1, version = p.version + 1, updated_at = @now
WHERE p.org_id = @org_id AND p.repository_id = @repository_id AND p.state IN ('open', 'queued')
  AND ((p.source_branch = @branch AND p.head <> @new_id::text) OR (p.target_branch = @branch AND p.base <> @new_id::text))
RETURNING p.id, p.revision_count, p.head, p.base, p.source_branch;

-- name: InsertPendingPullRevisions :exec
-- The revisions a push gave the pull requests it moved, in one statement from lists of equal length: their facts are marked pending for the
-- job that reads them (a rewrite and the merge base need the repository's history).
INSERT INTO git.pull_revisions (org_id, id, repository_id, pull_request_id, seq, head, base, is_pending, pushed_side, pushed_from, actor_kind, actor, created_at)
SELECT @org_id, a.id, @repository_id, b.pull_request_id, c.seq, d.head, e.base, true, f.side, @old_id::text, @actor_kind, @actor, @now
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS a(id, n)
JOIN unnest(@pull_request_ids::uuid[]) WITH ORDINALITY AS b(pull_request_id, n) ON b.n = a.n
JOIN unnest(@seqs::int[]) WITH ORDINALITY AS c(seq, n) ON c.n = a.n
JOIN unnest(@heads::text[]) WITH ORDINALITY AS d(head, n) ON d.n = a.n
JOIN unnest(@bases::text[]) WITH ORDINALITY AS e(base, n) ON e.n = a.n
JOIN unnest(@sides::text[]) WITH ORDINALITY AS f(side, n) ON f.n = a.n;

-- name: ListPendingPullRevisions :many
-- The next revisions of a repository whose facts are still to be read, the ones tried least first, locked so that two jobs do not read
-- the same; with what the job needs of their pull request.
SELECT r.id, r.pull_request_id, r.seq, r.head, r.base, r.pushed_side, r.pushed_from, r.settle_attempts,
       p.number, p.revision_count, p.merge_base
FROM git.pull_revisions r
JOIN git.pull_requests p ON p.org_id = r.org_id AND p.id = r.pull_request_id
WHERE r.org_id = @org_id AND r.repository_id = @repository_id AND r.is_pending AND r.settle_attempts < @max_attempts::int
ORDER BY r.settle_attempts, r.created_at, r.id
LIMIT @page_size::int
FOR UPDATE SKIP LOCKED;

-- name: SettlePullRevision :exec
-- The facts a job read of a revision: whether it rewrote history.
UPDATE git.pull_revisions SET is_pending = false, is_forced = @is_forced WHERE org_id = @org_id AND id = @id;

-- name: FailPullRevision :exec
-- A revision whose facts could not be read this time.
UPDATE git.pull_revisions SET settle_attempts = settle_attempts + 1 WHERE org_id = @org_id AND id = @id;

-- name: SetPullMergeBase :exec
-- The merge base a job read, for the pull request still at that revision.
UPDATE git.pull_requests SET merge_base = @merge_base WHERE org_id = @org_id AND id = @id AND revision_count = @revision_count;

-- name: CountPendingPullRevisions :one
-- Whether any revision of the repository still waits for its facts (and may be tried again).
SELECT count(*)::int FROM (SELECT 1 FROM git.pull_revisions WHERE org_id = @org_id AND repository_id = @repository_id AND is_pending AND settle_attempts < @max_attempts::int LIMIT 1) x;

-- name: ErasePullRevisions :execrows
-- A batch of an Organization's pull request revisions, for its deletion.
DELETE FROM git.pull_revisions
WHERE git.pull_revisions.org_id = @org_id::uuid AND git.pull_revisions.id IN (
    SELECT git.pull_revisions.id FROM git.pull_revisions WHERE git.pull_revisions.org_id = @org_id::uuid ORDER BY git.pull_revisions.id LIMIT @batch::int
);

-- name: ErasePullRequests :execrows
-- A batch of an Organization's pull requests, for its deletion; the revisions are gone first, so each takes no others with it.
DELETE FROM git.pull_requests
WHERE git.pull_requests.org_id = @org_id::uuid AND git.pull_requests.id IN (
    SELECT p.id FROM git.pull_requests p WHERE p.org_id = @org_id::uuid ORDER BY p.id LIMIT @batch::int
);

-- name: LockPullRepository :exec
-- Orders the units that open a pull request on a repository and the units that record a push to it: whichever comes second waits for the
-- first, so a pull request opened while a branch moves ends at the tip the push left.
SELECT pg_advisory_xact_lock(hashtextextended(CAST(@org_id::uuid AS text) || '/' || CAST(@repository_id::uuid AS text), 0));
