-- name: LandPullRequest :one
-- A pull request that Git merged; no row when it is merged already.
UPDATE git.pull_requests SET state = 'merged', is_draft = false, merge_commit = @merge_commit, merge_method = @merge_method, merged_by = @merged_by::uuid, merged_at = @now::timestamptz,
    closed_by = NULL, closed_at = NULL, version = version + 1, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND state <> 'merged'
RETURNING *;

-- name: OtherPullsOfBranch :one
-- The number of a live pull request, but one, that comes from a branch or goes to it; no row when there is none.
SELECT p.number FROM (
    (SELECT s.number FROM git.pull_requests s WHERE s.org_id = @org_id AND s.repository_id = @repository_id AND s.source_branch = @branch::text AND s.state IN ('open', 'queued') AND s.id <> @id::uuid LIMIT 1)
    UNION ALL
    (SELECT t.number FROM git.pull_requests t WHERE t.org_id = @org_id AND t.repository_id = @repository_id AND t.target_branch = @branch::text AND t.state IN ('open', 'queued') AND t.id <> @id::uuid LIMIT 1)
) p LIMIT 1;

-- name: PullsToTest :many
-- The live pull requests among those named, for the merge each is tested with, which is one more.
UPDATE git.pull_requests SET test_count = COALESCE(test_count, 0) + 1
WHERE org_id = @org_id AND repository_id = @repository_id AND id = ANY(@ids::uuid[]) AND state IN ('open', 'queued')
RETURNING id, number, COALESCE(test_count, 0)::bigint AS test_count, head, source_branch, target_branch, author_actor_kind, author_principal;

-- name: PullUnderTest :one
-- Where a live pull request is, and which merge to test is its newest.
SELECT head, COALESCE(test_count, 0)::bigint AS test_count FROM git.pull_requests
WHERE org_id = @org_id AND id = @id AND state IN ('open', 'queued');
