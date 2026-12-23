-- name: LockPullChecks :exec
-- The lock a result and a merge both take before they write or read the results of a pull request, so that a run that starts while a merge is
-- decided is either seen by it or comes after it. A result that is not there yet has no row to lock.
SELECT pg_advisory_xact_lock(hashtextextended(@key::text, 0));

-- name: PullOfNumber :one
-- The pull request a result is of.
SELECT id, state FROM git.pull_requests WHERE org_id = @org_id AND repository_id = @repository_id AND number = @number;

-- name: SavePullCheck :execrows
-- A result. It takes the place of one of an earlier merge to test or an earlier run, and of its own run while that had not ended; no row when a
-- later one is there, or the most a pull request holds.
INSERT INTO git.pull_checks (org_id, id, repository_id, pull_request_id, source_id, name, step, is_proposed, head, base, test_number, flight, run, state, reason, started_at, ended_at, updated_at)
SELECT @org_id::uuid, @id::uuid, @repository_id::uuid, @pull_request_id::uuid, @source_id::uuid, @name::text, @step::text, @is_proposed::boolean, @head::text, @base::text, @test_number::bigint, @flight::uuid,
    @run::bigint, @state::text, @reason::text, @started_at::timestamptz, sqlc.narg('ended_at')::timestamptz, @now::timestamptz
WHERE (SELECT count(*) FROM git.pull_checks v WHERE v.org_id = @org_id AND v.pull_request_id = @pull_request_id) < @most::int
    OR EXISTS (SELECT 1 FROM git.pull_checks v WHERE v.org_id = @org_id AND v.pull_request_id = @pull_request_id AND v.source_id = @source_id AND v.is_proposed = @is_proposed AND v.step = @step)
ON CONFLICT (org_id, pull_request_id, source_id, is_proposed, step) DO UPDATE
SET name = excluded.name, head = excluded.head, base = excluded.base, test_number = excluded.test_number, flight = excluded.flight, run = excluded.run, state = excluded.state, reason = excluded.reason,
    started_at = excluded.started_at, ended_at = excluded.ended_at, updated_at = excluded.updated_at
WHERE (excluded.test_number, excluded.run) > (git.pull_checks.test_number, git.pull_checks.run)
    OR ((excluded.test_number, excluded.run) = (git.pull_checks.test_number, git.pull_checks.run) AND git.pull_checks.state = 'pending');

-- name: DropOldPullChecks :exec
-- Removes what an earlier commit left behind: a pipeline or a step that runs no more would stay for ever.
DELETE FROM git.pull_checks WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND test_number < @test_number AND head <> @head;

-- name: WithdrawPullCheck :exec
-- Takes back what a pipeline said, its steps included: its file does not run for the pull request.
DELETE FROM git.pull_checks WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND source_id = @source_id AND is_proposed = @is_proposed
    AND (test_number, run) <= (@test_number::bigint, @run::bigint);

-- name: DropOldPullSteps :exec
-- Removes the steps of the earlier runs of a pipeline when a later one has ended: a step its file no longer has would stay for ever.
DELETE FROM git.pull_checks WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND source_id = @source_id AND is_proposed = @is_proposed AND step <> ''
    AND (test_number, run) < (@test_number::bigint, @run::bigint);

-- name: PullChecks :many
-- The results of a pull request for the commit it is at.
SELECT * FROM git.pull_checks WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND head = @head
ORDER BY is_proposed, name, source_id, step LIMIT @cap::int;

-- name: ErasePullChecksOfRepository :execrows
-- Erases a batch of the results on the pull requests of a repository that is being purged.
DELETE FROM git.pull_checks WHERE (org_id, id) IN
    (SELECT v.org_id, v.id FROM git.pull_checks v WHERE v.org_id = @org_id AND v.repository_id = @repository_id LIMIT @batch::int);

-- name: ErasePullChecks :execrows
-- Erases a batch of the results of an Organization that is being deleted.
DELETE FROM git.pull_checks WHERE (org_id, id) IN (SELECT v.org_id, v.id FROM git.pull_checks v WHERE v.org_id = @org_id LIMIT @batch::int);

-- name: ChecksSeen :many
-- The names of the checks that the target's pipeline files reported since a time, on the pull requests of a repository, or of the whole
-- Organization when none is given, among the pipelines named.
SELECT DISTINCT name, step FROM git.pull_checks
WHERE org_id = @org_id AND (sqlc.narg('repository_id')::uuid IS NULL OR repository_id = sqlc.narg('repository_id')::uuid)
    AND name = ANY(@names::text[]) AND NOT is_proposed AND updated_at > @since::timestamptz
ORDER BY name, step LIMIT @cap::int;
