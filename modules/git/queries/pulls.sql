-- name: TakePullNumber :one
-- The next pull request number of a repository, and the counter moved past it; the counter is made on first use.
INSERT INTO git.pull_counters (org_id, id, repository_id, next_number) VALUES (@org_id, @id, @repository_id, 2)
ON CONFLICT (org_id, repository_id) DO UPDATE SET next_number = git.pull_counters.next_number + 1
RETURNING next_number - 1 AS number;

-- name: InsertPullRequest :one
-- A new pull request, open or a draft. Both sides start at the push number that was the last issued before its branches were read: a push
-- numbered at or below it is already in what was read and is ignored when it is followed. No row when another between the two branches is open:
-- that ends no transaction, so what the unit did before stands.
INSERT INTO git.pull_requests (org_id, id, repository_id, number, is_draft, title, body_sealed, source_branch, target_branch, head, base, merge_base,
    author_actor_kind, author_principal, author_on_behalf_of, reverts_number, source_push_order, target_push_order, created_at, updated_at)
VALUES (@org_id, @id, @repository_id, @number, @is_draft, @title, @body_sealed, @source_branch, @target_branch, @head, @base, @merge_base,
    @author_actor_kind, @author_principal, @author_on_behalf_of, @reverts_number, @push_floor::bigint, @push_floor::bigint, @now, @now)
ON CONFLICT (org_id, repository_id, source_branch, target_branch) WHERE state IN ('open', 'queued') DO NOTHING
RETURNING *;

-- name: GetPullRequest :one
-- A pull request of a repository by its number, read and not locked.
SELECT * FROM git.pull_requests WHERE org_id = @org_id AND repository_id = @repository_id AND number = @number;

-- name: InsertPullRevision :exec
-- A revision of a pull request.
INSERT INTO git.pull_revisions (org_id, id, repository_id, pull_request_id, seq, head, base, is_forced, actor_kind, actor, pusher_kind, pusher, created_at)
VALUES (@org_id, @id, @repository_id, @pull_request_id, @seq, @head, @base, @is_forced, @actor_kind, @actor, sqlc.narg('pusher_kind')::text, sqlc.narg('pusher')::uuid, @now);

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
-- A page of the pull requests of a repository, newest first, with no narrowing: the unique index on the number of the repository is read from the cursor on.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsInState :many
-- A page of the pull requests of a repository that are in a state, newest first, from the index of the state and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND state = @state::text
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsByAuthor :many
-- A page of the pull requests a principal opened, newest first, from the index of the author and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND author_principal = @author::uuid
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsByAuthorInState :many
-- A page of the pull requests a principal opened that are in a state, newest first, from the index of the author, the state and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND author_principal = @author::uuid AND state = @state::text
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsBySource :many
-- A page of the pull requests whose source is a branch, newest first, from the index of the source branch and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND source_branch = @source_branch::text
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsBySourceInState :many
-- A page of the pull requests whose source is a branch and that are in a state, newest first, from the index of the source branch, the state and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND source_branch = @source_branch::text AND state = @state::text
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsByTarget :many
-- A page of the pull requests whose target is a branch, newest first, from the index of the target branch and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND target_branch = @target_branch::text
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
ORDER BY number DESC
LIMIT @page_size::int;

-- name: ListPullRequestsByTargetInState :many
-- A page of the pull requests whose target is a branch and that are in a state, newest first, from the index of the target branch, the state and the number.
SELECT * FROM git.pull_requests
WHERE org_id = @org_id AND repository_id = @repository_id AND target_branch = @target_branch::text AND state = @state::text
  AND number < COALESCE(NULLIF(@after::int, 0), 2147483647)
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

-- name: PullsToFollow :one
-- Whether a live pull request of the repository has the branch as its source or its target and has not followed a push as new as this one: the
-- one indexed question the follow of a push asks before it takes the pull lock, so a push to a branch that no live pull request names takes no
-- lock of any pull request.
SELECT (
    EXISTS (SELECT 1 FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = @branch::text AND s.state IN ('open', 'queued')
        AND s.source_push_order < @push_order::bigint)
    OR EXISTS (SELECT 1 FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = @branch::text AND t.state IN ('open', 'queued')
        AND t.target_push_order < @push_order::bigint)
)::boolean AS follows;

-- name: PullsNameBranch :one
-- Whether a live pull request of the repository has the branch as its source or its target: a read of the branch that could not be made is
-- tried again only while one does.
SELECT (
    EXISTS (SELECT 1 FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = @branch::text AND s.state IN ('open', 'queued'))
    OR EXISTS (SELECT 1 FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = @branch::text AND t.state IN ('open', 'queued'))
)::boolean AS named;

-- name: PullsPastPushElsewhere :one
-- Whether a live pull request that names the branch has followed a later push than the one given and holds another commit than the one read:
-- the read may be older than that push, so it does not say which of the two is right.
SELECT (
    EXISTS (SELECT 1 FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = @branch::text AND s.state IN ('open', 'queued')
        AND s.source_push_order > @push_order::bigint AND s.head <> @tip::text)
    OR EXISTS (SELECT 1 FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = @branch::text AND t.state IN ('open', 'queued')
        AND t.target_push_order > @push_order::bigint AND t.base <> @tip::text)
)::boolean AS elsewhere;

-- name: SetPullsToBranchTip :many
-- Brings every live pull request that names the branch to the commit the branch was read at, in one statement whatever their number: the ones
-- that hold another commit on that side, and have followed no later push than the one given (the read was made after every push numbered at or
-- below it moved the branch, and may be older than a later one). Each gets its next revision. The rows are locked in the order of their ids, and
-- the caller holds the repository's pull lock.
WITH behind AS (
    SELECT l.id, (l.source_branch = @branch::text) AS on_source
    FROM git.pull_requests l
    WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.state IN ('open', 'queued')
      AND ((l.source_branch = @branch::text AND l.source_push_order <= @push_order::bigint AND l.head <> @tip::text)
        OR (l.target_branch = @branch::text AND l.target_push_order <= @push_order::bigint AND l.base <> @tip::text))
    ORDER BY l.id
    FOR UPDATE
)
UPDATE git.pull_requests AS p SET
    head = CASE WHEN behind.on_source THEN @tip::text ELSE p.head END,
    base = CASE WHEN behind.on_source THEN p.base ELSE @tip::text END,
    revision_count = p.revision_count + 1, version = p.version + 1, updated_at = @now
FROM behind
WHERE p.org_id = @org_id AND p.id = behind.id
RETURNING p.id, p.revision_count, p.head, p.base, p.source_branch;

-- name: FollowPushOnPulls :many
-- What a push to a branch does to every live pull request of the repository that has it as source or target, in one statement and with no
-- Git process. A pull request keeps the number of the last push it followed on each side, and follows a push only when the push's number is
-- larger: the pushes of a branch reach this statement in any order and more than once, and each pull request ends at the tip of the push with the
-- largest number it was given (a smaller or equal number changes nothing). A pull request whose tip is already the new one is moved by
-- nothing but its number; so is one when the branch was deleted (new_id empty), which leaves the pull request as it is. The rows are locked in the
-- order of their ids, as every other writer of several pull requests takes them, and the caller holds the repository's pull lock. It answers every
-- pull request that follows the push, with whether its tip moved, for InsertPendingPullRevisions.
WITH locked AS (
    SELECT l.id,
           (l.source_branch = @branch AND l.source_push_order < @push_order::bigint) AS on_source,
           (l.target_branch = @branch AND l.target_push_order < @push_order::bigint) AS on_target,
           @new_id::text <> '' AND ((l.source_branch = @branch AND l.source_push_order < @push_order::bigint AND l.head <> @new_id::text)
               OR (l.target_branch = @branch AND l.target_push_order < @push_order::bigint AND l.base <> @new_id::text)) AS moves
    FROM git.pull_requests l
    WHERE l.org_id = @org_id AND l.repository_id = @repository_id AND l.state IN ('open', 'queued')
      AND ((l.source_branch = @branch AND l.source_push_order < @push_order::bigint) OR (l.target_branch = @branch AND l.target_push_order < @push_order::bigint))
    ORDER BY l.id
    FOR UPDATE
)
UPDATE git.pull_requests AS p SET
    head = CASE WHEN locked.moves AND locked.on_source THEN @new_id::text ELSE p.head END,
    base = CASE WHEN locked.moves AND locked.on_target THEN @new_id::text ELSE p.base END,
    source_push_order = CASE WHEN locked.on_source THEN @push_order::bigint ELSE p.source_push_order END,
    target_push_order = CASE WHEN locked.on_target THEN @push_order::bigint ELSE p.target_push_order END,
    revision_count = p.revision_count + CASE WHEN locked.moves THEN 1 ELSE 0 END,
    version = p.version + CASE WHEN locked.moves THEN 1 ELSE 0 END,
    updated_at = CASE WHEN locked.moves THEN @now ELSE p.updated_at END
FROM locked
WHERE p.org_id = @org_id AND p.id = locked.id
RETURNING p.id, p.revision_count, p.head, p.base, p.source_branch, locked.moves::boolean AS moved;

-- name: SetPullRequestTips :one
-- The head and base of a pull request that was reopened after its branches moved (or that a read of the tips found moved), as its next
-- revision, at the version that was read; no row when the version moved. A reopening gives the push numbers the floor it read before it read Git.
UPDATE git.pull_requests SET head = @head, base = @base, revision_count = revision_count + 1, version = version + 1, updated_at = @now,
    source_push_order = GREATEST(source_push_order, @push_floor::bigint), target_push_order = GREATEST(target_push_order, @push_floor::bigint)
WHERE org_id = @org_id AND id = @id AND version = @version
RETURNING *;

-- name: StampPullPushFloor :one
-- The push numbers of a pull request raised to the floor read before its branches were read again, when that found them where the pull
-- request had them: no revision, no change of the version.
UPDATE git.pull_requests SET source_push_order = GREATEST(source_push_order, @push_floor::bigint), target_push_order = GREATEST(target_push_order, @push_floor::bigint)
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: InsertPendingPullRevisions :exec
-- The revisions a push gave the pull requests it moved, in one statement from lists of equal length: their facts are marked pending for the
-- job that reads them (a rewrite and the merge base need the repository's history). The lists are read side by side: joined by their positions
-- they cost the square of their length, and a push to a busy target moves thousands.
INSERT INTO git.pull_revisions (org_id, id, repository_id, pull_request_id, seq, head, base, is_pending, pushed_side, actor_kind, actor, pusher_kind, pusher, created_at)
SELECT @org_id::uuid, unnest(@ids::uuid[]), @repository_id::uuid, unnest(@pull_request_ids::uuid[]), unnest(@seqs::int[]), unnest(@heads::text[]), unnest(@bases::text[]),
    true, unnest(@sides::text[]), @actor_kind::text, @actor::uuid, sqlc.narg('pusher_kind')::text, sqlc.narg('pusher')::uuid, @now::timestamptz;

-- name: PushFloor :one
-- The number of the last push of the Organization that was recorded, as far as this statement can see: what a pull request holds as the
-- floor of its push numbers when it is made or reopened from a read of Git that began after this one, since every push numbered at or
-- below it had moved its ref in Git before it was numbered.
SELECT COALESCE(max(last_order), 0)::bigint AS floor FROM git.push_counters WHERE org_id = @org_id;

-- name: ClaimPendingPullRevisions :many
-- The next revisions of a repository whose facts are still to be read, the ones tried least first, in one short statement: each is marked as
-- taken at the time of the claim (the name of the claim: only the job that holds it releases or settles the revision), and no other job takes
-- it until the lease is over or the wait after a read that was put off is. Only the revisions are locked while the statement runs. Each comes
-- with the head of the revision before it, which the push moved the branch from as far as the pull request knows. The claim costs no
-- attempt: an attempt is charged only when the read of the revision fails for a cause that is its own.
WITH picked AS (
    SELECT revs.id FROM git.pull_revisions AS revs
    WHERE revs.org_id = @org_id AND revs.repository_id = @repository_id AND revs.is_pending
      AND (revs.settle_claimed_at IS NULL OR revs.settle_claimed_at < @lease_before::timestamptz)
      AND (revs.settle_retry_at IS NULL OR revs.settle_retry_at <= @now::timestamptz)
    ORDER BY revs.settle_attempts, revs.created_at, revs.id
    LIMIT @page_size::int
    FOR UPDATE SKIP LOCKED
), claimed AS (
    UPDATE git.pull_revisions AS c SET settle_claimed_at = @now::timestamptz
    FROM picked
    WHERE c.org_id = @org_id AND c.id = picked.id
    RETURNING c.id, c.pull_request_id, c.seq, c.head, c.base, c.pushed_side, c.settle_attempts, c.settle_deferrals
)
SELECT claimed.id, claimed.pull_request_id, claimed.seq, claimed.head, claimed.base, claimed.pushed_side, claimed.settle_attempts, claimed.settle_deferrals,
       p.number, COALESCE(prev.head, '')::text AS previous_head
FROM claimed
JOIN git.pull_requests p ON p.org_id = @org_id AND p.id = claimed.pull_request_id
LEFT JOIN git.pull_revisions prev ON prev.org_id = @org_id AND prev.pull_request_id = claimed.pull_request_id AND prev.seq = claimed.seq - 1
ORDER BY claimed.pull_request_id, claimed.seq;

-- name: SettlePullRevision :execrows
-- The facts a job read of a revision: whether it rewrote history, or that its commits are no longer in the repository. A revision is
-- written once, by the job that holds its claim: it must still be pending and still claimed at the time the job was given (a revision is
-- never written at other commits, so the commits are no guard). No row when another job settled it, or took it after the lease.
UPDATE git.pull_revisions SET is_pending = false, is_forced = @is_forced, is_unknown = @is_unknown, settle_claimed_at = NULL
WHERE org_id = @org_id AND id = @id AND is_pending AND settle_claimed_at = @claimed_at::timestamptz;

-- name: ChargePullRevisions :many
-- Revisions whose read failed for a cause that is their own (an answer too large, a read that took longer than a read may): each costs an
-- attempt and is freed, to be taken again after the time given, and one that has now been tried as many times as a revision is becomes unread, with the reason, and is pending no more.
-- Only the revisions of the claim named are touched. It answers the ones that became unread.
UPDATE git.pull_revisions SET settle_claimed_at = NULL, settle_attempts = settle_attempts + 1, settle_retry_at = @after::timestamptz,
    is_unread = settle_attempts + 1 >= @max_attempts::int, is_pending = settle_attempts + 1 < @max_attempts::int,
    unread_reason = CASE WHEN settle_attempts + 1 >= @max_attempts::int THEN @reason::text ELSE '' END
WHERE org_id = @org_id AND is_pending AND settle_claimed_at = @claimed_at::timestamptz AND id = ANY(@ids::uuid[])
RETURNING id, is_unread;

-- name: ReleasePullRevisions :exec
-- Revisions a job took and did not finish before its time was over: they cost nothing. The one the time ran out on waits a short while
-- (after) before any job takes it, so it is not the first taken again by the run that follows at once; the ones the run did not reach are
-- free at once (no time given).
UPDATE git.pull_revisions SET settle_claimed_at = NULL, settle_retry_at = COALESCE(sqlc.narg('after')::timestamptz, settle_retry_at)
WHERE org_id = @org_id AND is_pending AND settle_claimed_at = @claimed_at::timestamptz AND id = ANY(@ids::uuid[]);

-- name: DeferPullRevisions :many
-- Revisions whose read could not be made for a cause that is not theirs (the role not ready or busy, a transport error): they cost no attempt;
-- each waits for the time given before any job takes it again, and the number of times it was put off grows, so the wait does. The waiting
-- has an end: a revision first put off give_up_after_seconds ago or more is given up on, unread with the reason unavailable, and it is
-- answered so the caller can say so.
UPDATE git.pull_revisions SET settle_claimed_at = NULL, settle_deferrals = settle_deferrals + 1, settle_retry_at = @after::timestamptz,
    settle_deferred_at = COALESCE(settle_deferred_at, @now::timestamptz),
    is_unread = COALESCE(settle_deferred_at, @now::timestamptz) + make_interval(secs => @give_up_after_seconds::float8) <= @now::timestamptz,
    is_pending = COALESCE(settle_deferred_at, @now::timestamptz) + make_interval(secs => @give_up_after_seconds::float8) > @now::timestamptz,
    unread_reason = CASE WHEN COALESCE(settle_deferred_at, @now::timestamptz) + make_interval(secs => @give_up_after_seconds::float8) <= @now::timestamptz THEN @reason::text ELSE '' END
WHERE org_id = @org_id AND is_pending AND settle_claimed_at = @claimed_at::timestamptz AND id = ANY(@ids::uuid[])
RETURNING id, is_unread;

-- name: RenewUnreadPullRevisions :execrows
-- A fresh attempt for the revisions of the pull requests that were given up on: a reopening, a push or a retip of a pull request is a
-- reason to try again.
UPDATE git.pull_revisions SET is_unread = false, unread_reason = '', is_pending = true, settle_attempts = 0, settle_deferrals = 0, settle_retry_at = NULL, settle_claimed_at = NULL, settle_deferred_at = NULL
WHERE org_id = @org_id AND is_unread AND pull_request_id = ANY(@pull_request_ids::uuid[]);

-- name: NextPullRevisionDue :one
-- When the first pending revision of the repository may be taken (after the wait of a read that was put off, and after the lease of a job
-- that took it), with how many are pending. It reads the one index of the pending revisions of a repository (the same as the claim, which
-- holds both times), and no row of the table.
SELECT count(*)::int AS pending, COALESCE(MIN(COALESCE(GREATEST(settle_retry_at, settle_claimed_at + make_interval(secs => @lease_seconds::float8)), @now::timestamptz)), @now::timestamptz)::timestamptz AS due
FROM git.pull_revisions WHERE org_id = @org_id AND repository_id = @repository_id AND is_pending;

-- name: SetPullMergeBase :exec
-- The merge base a job read, for the pull request still at that revision, and only when it differs from what the pull request holds: the
-- version moves with it, so the ETag of the pull request changes when its merge base does.
UPDATE git.pull_requests SET merge_base = @merge_base, version = version + 1
WHERE org_id = @org_id AND id = @id AND revision_count = @revision_count AND merge_base <> @merge_base;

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
