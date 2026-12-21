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

-- name: GetPullRequestByID :one
-- A pull request by its id, read and not locked.
SELECT * FROM git.pull_requests WHERE org_id = @org_id AND id = @id;

-- name: LockPullRequestByID :one
-- A pull request by its id, locked for a change. A unit that locks more than one pull request, or locks one after it took a lock of the
-- repository, takes the repository's pull lock first (LockPullRepository).
SELECT * FROM git.pull_requests WHERE org_id = @org_id AND id = @id FOR UPDATE;

-- name: OpenPullBetween :one
-- The number of a pull request that is still open (or queued) between the two branches of a repository; no row when there is none.
SELECT number FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND source_branch = @source_branch AND target_branch = @target_branch AND state IN ('open', 'queued')
LIMIT 1;

-- name: ListPullRequests :many
-- A page of the pull requests of a repository, newest first, with none of the narrowings that have an index of their own: the number
-- index of the repository is read from the cursor on, and only the rows of the page.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id
  AND (@after::int = 0 OR number < @after::int)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsInState :many
-- A page of the pull requests of a repository that are in a state, newest first, read through the index of the state.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND state = @state::text
  AND (@after::int = 0 OR number < @after::int)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsByAuthor :many
-- A page of the pull requests a principal opened, newest first, read through the index of the author; the other narrowings are applied to
-- those rows.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND author_principal = @author::uuid
  AND (@state::text = '' OR state = @state::text)
  AND (@source_branch::text = '' OR source_branch = @source_branch::text)
  AND (@target_branch::text = '' OR target_branch = @target_branch::text)
  AND (@after::int = 0 OR number < @after::int)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsBySource :many
-- A page of the pull requests whose source is a branch, newest first, read through the index of the source branch.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND source_branch = @source_branch::text
  AND (@state::text = '' OR state = @state::text)
  AND (@target_branch::text = '' OR target_branch = @target_branch::text)
  AND (@after::int = 0 OR number < @after::int)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsByTarget :many
-- A page of the pull requests whose target is a branch, newest first, read through the index of the target branch.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND target_branch = @target_branch::text
  AND (@state::text = '' OR state = @state::text)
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

-- name: PullNamesBranch :one
-- Whether a live pull request of the repository has the branch as its source or its target, read through the two indexes of live pull
-- requests: a push to a branch that none names takes no lock and moves nothing.
SELECT (
    EXISTS (SELECT 1 FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = @branch::text AND s.state IN ('open', 'queued'))
    OR EXISTS (SELECT 1 FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = @branch::text AND t.state IN ('open', 'queued'))
)::boolean AS named;

-- name: PullsNameAnyBranch :one
-- Whether a live pull request of the repository has any of the branches as its source or its target: the one question a push that moves
-- several refs asks before it takes the pull lock of the repository once, for all of them.
SELECT (
    EXISTS (SELECT 1 FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = ANY(@branches::text[]) AND s.state IN ('open', 'queued'))
    OR EXISTS (SELECT 1 FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = ANY(@branches::text[]) AND t.state IN ('open', 'queued'))
)::boolean AS named;

-- name: AdvancePullsOnBranch :many
-- What a push to a branch does to every live pull request of the repository that has it as source or target, in one statement and with no
-- Git process: each is moved to the new tip, and the statement answers the pull requests it moved with the number of their new revision,
-- for InsertPendingPullRevisions. A pull request already at the tip is left alone. The rows are locked in the order of their ids, as every
-- other writer of several pull requests takes them, so two writers of the same pull requests never wait for each other in a circle.
WITH locked AS (
    SELECT l.id FROM git.pull_requests l
    WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.state IN ('open', 'queued')
      AND ((l.source_branch = @branch AND l.head <> @new_id::text) OR (l.target_branch = @branch AND l.base <> @new_id::text))
    ORDER BY l.id
    FOR UPDATE
)
UPDATE git.pull_requests AS p SET
    head = CASE WHEN p.source_branch = @branch THEN @new_id::text ELSE p.head END,
    base = CASE WHEN p.target_branch = @branch THEN @new_id::text ELSE p.base END,
    revision_count = p.revision_count + 1, version = p.version + 1, updated_at = @now
FROM locked
WHERE p.org_id = @org_id AND p.id = locked.id
RETURNING p.id, p.revision_count, p.head, p.base, p.source_branch;

-- name: SetPullRequestTips :one
-- The head and base of a pull request that was reopened after its branches moved, as its next revision, at the version that was read; no
-- row when the version moved.
UPDATE git.pull_requests SET head = @head, base = @base, revision_count = revision_count + 1, version = version + 1, updated_at = @now
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: InsertPendingPullRevisions :exec
-- The revisions a push gave the pull requests it moved, in one statement from lists of equal length: their facts are marked pending for the
-- job that reads them (a rewrite and the merge base need the repository's history).
INSERT INTO git.pull_revisions (org_id, id, repository_id, pull_request_id, seq, head, base, is_pending, pushed_side, actor_kind, actor, created_at)
SELECT @org_id, a.id, @repository_id, b.pull_request_id, c.seq, d.head, e.base, true, f.side, @actor_kind, @actor, @now
FROM unnest(@ids::uuid[]) WITH ORDINALITY AS a(id, n)
JOIN unnest(@pull_request_ids::uuid[]) WITH ORDINALITY AS b(pull_request_id, n) ON b.n = a.n
JOIN unnest(@seqs::int[]) WITH ORDINALITY AS c(seq, n) ON c.n = a.n
JOIN unnest(@heads::text[]) WITH ORDINALITY AS d(head, n) ON d.n = a.n
JOIN unnest(@bases::text[]) WITH ORDINALITY AS e(base, n) ON e.n = a.n
JOIN unnest(@sides::text[]) WITH ORDINALITY AS f(side, n) ON f.n = a.n;

-- name: ClaimPendingPullRevisions :many
-- The next revisions of a repository whose facts are still to be read, the ones tried least first, in one short statement: each is marked as
-- taken (its attempt counted now, so a read that is too slow to finish still counts, and no other job takes it until the lease is over),
-- and only the revisions are locked while the statement runs. Each comes with the head of the revision before it, which the push moved the
-- branch from as far as the pull request knows.
WITH picked AS (
    SELECT revs.id FROM git.pull_revisions AS revs
    WHERE revs.org_id = @org_id AND revs.repository_id = @repository_id AND revs.is_pending AND revs.settle_attempts < @max_attempts::int
      AND (revs.settle_claimed_at IS NULL OR revs.settle_claimed_at < @lease_before::timestamptz)
    ORDER BY revs.settle_attempts, revs.created_at, revs.id
    LIMIT @page_size::int
    FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE git.pull_revisions AS c SET settle_attempts = c.settle_attempts + 1, settle_claimed_at = @now
    FROM picked
    WHERE c.org_id = @org_id AND c.id = picked.id
    RETURNING c.id, c.pull_request_id, c.seq, c.head, c.base, c.pushed_side, c.settle_attempts
)
SELECT claimed.id, claimed.pull_request_id, claimed.seq, claimed.head, claimed.base, claimed.pushed_side, claimed.settle_attempts,
       p.number, COALESCE(prev.head, '')::text AS previous_head
FROM claimed
JOIN git.pull_requests p ON p.org_id = @org_id AND p.id = claimed.pull_request_id
LEFT JOIN git.pull_revisions prev ON prev.org_id = @org_id AND prev.pull_request_id = claimed.pull_request_id AND prev.seq = claimed.seq - 1
ORDER BY claimed.pull_request_id, claimed.seq;

-- name: SettlePullRevision :execrows
-- The facts a job read of a revision, written only while the revision is still pending and still at the commits that were read: whether it
-- rewrote history, or that its commits are no longer in the repository. No row when another run settled it first.
UPDATE git.pull_revisions SET is_pending = false, is_forced = @is_forced, is_unknown = @is_unknown, settle_claimed_at = NULL
WHERE org_id = @org_id AND id = @id AND is_pending AND head = @head AND base = @base;

-- name: ReleasePullRevisions :exec
-- Revisions a job took and could not read: they are free for the next job, the attempt they cost kept.
UPDATE git.pull_revisions SET settle_claimed_at = NULL
WHERE org_id = @org_id AND is_pending AND id = ANY(@ids::uuid[]);

-- name: RefundPullRevisions :exec
-- Revisions a job took and never tried before its time was over: they are free for the next job, and the attempt they cost is given back.
UPDATE git.pull_revisions SET settle_claimed_at = NULL, settle_attempts = GREATEST(settle_attempts - 1, 0)
WHERE org_id = @org_id AND is_pending AND id = ANY(@ids::uuid[]);

-- name: SetPullMergeBase :exec
-- The merge base a job read, for the pull request still at that revision.
UPDATE git.pull_requests SET merge_base = @merge_base WHERE org_id = @org_id AND id = @id AND revision_count = @revision_count;

-- name: CountPendingPullRevisions :one
-- Whether any revision of the repository still waits for its facts (and may be tried again).
SELECT count(*)::int FROM (SELECT 1 FROM git.pull_revisions WHERE org_id = @org_id AND repository_id = @repository_id AND is_pending AND settle_attempts < @max_attempts::int LIMIT 1) x;

-- name: ErasePullRevisionsOfRepository :execrows
-- A batch of the pull request revisions of one repository, for its purge.
DELETE FROM git.pull_revisions
WHERE git.pull_revisions.org_id = @org_id::uuid AND git.pull_revisions.id IN (
    SELECT git.pull_revisions.id FROM git.pull_revisions
    WHERE git.pull_revisions.org_id = @org_id::uuid AND git.pull_revisions.repository_id = @repository_id::uuid ORDER BY git.pull_revisions.id LIMIT @batch::int
);

-- name: ErasePullRequestsOfRepository :execrows
-- A batch of the pull requests of one repository, for its purge; the revisions are gone first, so each takes no others with it.
DELETE FROM git.pull_requests
WHERE git.pull_requests.org_id = @org_id::uuid AND git.pull_requests.id IN (
    SELECT p.id FROM git.pull_requests p WHERE p.org_id = @org_id::uuid AND p.repository_id = @repository_id::uuid ORDER BY p.id LIMIT @batch::int
);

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
