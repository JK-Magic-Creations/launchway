-- name: MarkPullViewed :execrows
-- A person viewed a change to a file of a pull request; a mark of the file takes the change viewed now. No row when they hold as many marks
-- there as they may.
INSERT INTO git.pull_viewed (org_id, id, repository_id, pull_request_id, person, path, change_id, viewed_at)
SELECT @org_id::uuid, @id::uuid, @repository_id::uuid, @pull_request_id::uuid, @person::uuid, @path::text, @change_id::text, @now::timestamptz
WHERE (SELECT count(*) FROM git.pull_viewed v WHERE v.org_id = @org_id AND v.pull_request_id = @pull_request_id AND v.person = @person) < @most::int
ON CONFLICT (org_id, pull_request_id, person, path) DO UPDATE SET change_id = excluded.change_id, viewed_at = excluded.viewed_at;

-- name: UnmarkPullViewed :exec
-- A person has not viewed a file of a pull request after all.
DELETE FROM git.pull_viewed WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND person = @person AND path = @path;

-- name: PullViewedBy :many
-- The marks of a person on the files of a pull request whose paths are given.
SELECT path, change_id FROM git.pull_viewed
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND person = @person AND path = ANY(@paths::text[]);

-- name: ErasePullViewedOfRepository :execrows
-- Erases a batch of the marks on the pull requests of a repository that is being purged.
DELETE FROM git.pull_viewed WHERE (org_id, id) IN
    (SELECT v.org_id, v.id FROM git.pull_viewed v WHERE v.org_id = @org_id AND v.repository_id = @repository_id LIMIT @batch::int);

-- name: ErasePullViewed :execrows
-- Erases a batch of the marks of an Organization that is being deleted.
DELETE FROM git.pull_viewed WHERE (org_id, id) IN (SELECT v.org_id, v.id FROM git.pull_viewed v WHERE v.org_id = @org_id LIMIT @batch::int);

-- name: SuggestedPullComments :many
-- The comments of a pull request with these ids, each with where the lines of its thread are now.
SELECT c.id, c.body_sealed, t.path, t.side, t.seen_commit, t.seen_start_line, t.seen_line, t.is_outdated
FROM git.pull_comments c JOIN git.pull_threads t ON t.org_id = c.org_id AND t.id = c.thread_id
WHERE c.org_id = @org_id AND c.pull_request_id = @pull_request_id AND c.id = ANY(@ids::uuid[]) AND c.deleted_at IS NULL;
