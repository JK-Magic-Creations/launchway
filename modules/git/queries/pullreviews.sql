-- name: InsertPullReview :one
-- A review, numbered after the last of its pull request, whose row the unit holds.
INSERT INTO git.pull_reviews (org_id, id, repository_id, pull_request_id, seq, revision, head, target_branch, verdict, body_sealed, actor_kind, actor, on_behalf_of, created_at)
SELECT @org_id, @id, @repository_id, @pull_request_id,
    (SELECT COALESCE(MAX(r.seq), 0) + 1 FROM git.pull_reviews r WHERE r.org_id = @org_id AND r.pull_request_id = @pull_request_id),
    @revision, @head, @target_branch, @verdict, @body_sealed, @actor_kind, @actor, sqlc.narg('on_behalf_of')::uuid, @now::timestamptz
RETURNING *;

-- name: GetPullReview :one
-- A review of a pull request.
SELECT * FROM git.pull_reviews WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND id = @id;

-- name: ListPullReviews :many
-- A page of the reviews of a pull request, oldest first, after the number given.
SELECT * FROM git.pull_reviews WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND seq > @after::int ORDER BY seq LIMIT @page_size::int;

-- name: StandingPullReviews :many
-- The last review of each reviewer that decides and was not dismissed.
SELECT DISTINCT ON (actor) id, seq, revision, head, target_branch, verdict, actor_kind, actor, created_at FROM git.pull_reviews
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND verdict <> 'comment' AND dismissed_at IS NULL
ORDER BY actor, seq DESC;

-- name: PullHeadPusher :one
-- Who brought the head commit of a pull request, by its last revision that is of that commit and no move of the target branch: the one it names as the
-- pusher, and its actor when it names none.
SELECT COALESCE(pusher_kind, actor_kind)::text AS actor_kind, COALESCE(pusher, actor)::uuid AS actor FROM git.pull_revisions
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND head = @head AND pushed_side <> 'target'
ORDER BY seq DESC LIMIT 1;

-- name: PullHeadBringers :many
-- Which of the people named ever brought the head commit of a pull request, whoever brought it last.
SELECT DISTINCT COALESCE(pusher, actor)::uuid AS actor FROM git.pull_revisions
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND head = @head AND pushed_side <> 'target' AND COALESCE(pusher, actor) = ANY(@people::uuid[])
ORDER BY actor LIMIT @cap::int;

-- name: DismissPullReview :one
-- A review dismissed with a reason; no row when it was dismissed before.
UPDATE git.pull_reviews SET dismissed_at = @now::timestamptz, dismissed_by = @dismissed_by::uuid, dismissed_reason_sealed = @dismissed_reason_sealed
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND id = @id AND dismissed_at IS NULL
RETURNING *;

-- name: AskPullReviewer :execrows
-- A reviewer asked, none when they were asked before.
INSERT INTO git.pull_reviewers (org_id, id, pull_request_id, reviewer, asked_by, asked_at) VALUES (@org_id, @id, @pull_request_id, @reviewer, @asked_by, @now::timestamptz)
ON CONFLICT (org_id, pull_request_id, reviewer) DO NOTHING;

-- name: RemovePullReviewer :execrows
-- A reviewer no longer asked: they reviewed, or the asking was taken back.
DELETE FROM git.pull_reviewers WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND reviewer = @reviewer;

-- name: ListPullReviewers :many
-- Who is asked for a review, in the order they were asked.
SELECT * FROM git.pull_reviewers WHERE org_id = @org_id AND pull_request_id = @pull_request_id ORDER BY asked_at, reviewer LIMIT @cap::int;

-- name: ErasePullReviewsOfRepository :execrows
-- A batch of the reviews of one repository, for its purge.
DELETE FROM git.pull_reviews
WHERE git.pull_reviews.org_id = @org_id::uuid AND git.pull_reviews.id IN (
    SELECT r.id FROM git.pull_reviews r WHERE r.org_id = @org_id::uuid AND r.repository_id = @repository_id::uuid ORDER BY r.id LIMIT @batch::int
);

-- name: ErasePullReviews :execrows
-- A batch of an Organization's reviews, for its deletion.
DELETE FROM git.pull_reviews
WHERE git.pull_reviews.org_id = @org_id::uuid AND git.pull_reviews.id IN (
    SELECT r.id FROM git.pull_reviews r WHERE r.org_id = @org_id::uuid ORDER BY r.id LIMIT @batch::int
);
