-- name: InsertPullThread :one
-- A thread, numbered after the last of its pull request, whose row the unit holds.
INSERT INTO git.pull_threads (org_id, id, repository_id, pull_request_id, seq, revision, at_commit, path, side, start_line, line, lines_sealed,
    seen_commit, seen_start_line, seen_line, comment_count, created_at)
SELECT @org_id, @id, @repository_id, @pull_request_id,
    (SELECT COALESCE(MAX(t.seq), 0) + 1 FROM git.pull_threads t WHERE t.org_id = @org_id AND t.pull_request_id = @pull_request_id),
    @revision, @at_commit, @path, @side, @start_line, @line, @lines_sealed, @at_commit, @start_line, @line, 1, @now::timestamptz
RETURNING *;

-- name: InsertPullComment :one
-- A comment of a thread, under the number the thread gave it.
INSERT INTO git.pull_comments (org_id, id, repository_id, pull_request_id, thread_id, review_id, seq, body_sealed, actor_kind, actor, on_behalf_of, created_at)
VALUES (@org_id, @id, @repository_id, @pull_request_id, @thread_id, sqlc.narg('review_id')::uuid, @seq, @body_sealed, @actor_kind, @actor, sqlc.narg('on_behalf_of')::uuid, @now::timestamptz)
RETURNING *;

-- name: GetPullThread :one
-- A thread of a pull request.
SELECT * FROM git.pull_threads WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND id = @id;

-- name: CountPullComment :one
-- The number of the next comment of a thread, none when it holds as many as it may.
UPDATE git.pull_threads SET comment_count = comment_count + 1
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND id = @id AND comment_count < @cap::int
RETURNING *;

-- name: ListPullThreads :many
-- A page of the threads of a pull request in the order they were started, after the number given; with open_only, those not resolved.
SELECT * FROM git.pull_threads
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND seq > @after::int AND (NOT @open_only::boolean OR resolved_at IS NULL)
ORDER BY seq LIMIT @page_size::int;

-- name: CommentsOfPullThreads :many
-- The comments of the threads given, in the order of each thread.
SELECT * FROM git.pull_comments WHERE org_id = @org_id AND thread_id = ANY(@thread_ids::uuid[]) ORDER BY thread_id, seq;

-- name: GetPullComment :one
-- A comment of a thread of a pull request.
SELECT * FROM git.pull_comments WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND thread_id = @thread_id AND id = @id;

-- name: EditPullComment :one
-- A comment with other words; no row when it was deleted.
UPDATE git.pull_comments SET body_sealed = @body_sealed, edited_at = @now::timestamptz
WHERE org_id = @org_id AND thread_id = @thread_id AND id = @id AND deleted_at IS NULL
RETURNING *;

-- name: DeletePullComment :execrows
-- A comment whose words are gone for good; that there was one stays. No row when it was deleted before.
UPDATE git.pull_comments SET body_sealed = NULL, deleted_at = @now::timestamptz
WHERE org_id = @org_id AND thread_id = @thread_id AND id = @id AND deleted_at IS NULL;

-- name: ResolvePullThread :one
-- A thread resolved, or opened again when nobody is named; no row when it is so already.
UPDATE git.pull_threads
SET resolved_by = sqlc.narg('resolved_by')::uuid, resolved_at = CASE WHEN sqlc.narg('resolved_by')::uuid IS NULL THEN NULL ELSE @now::timestamptz END
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND id = @id AND (resolved_by IS NULL) <> (sqlc.narg('resolved_by')::uuid IS NULL)
RETURNING *;

-- name: CountOpenPullThreads :one
-- How many threads of a pull request are not resolved.
SELECT count(*)::int FROM git.pull_threads WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND resolved_at IS NULL;

-- name: PullThreadsToPlace :many
-- The threads on a file of a pull request that were last looked for in another commit than the one their side is at now.
SELECT id, path, side, seen_commit, seen_start_line, seen_line FROM git.pull_threads
WHERE org_id = @org_id AND pull_request_id = @pull_request_id AND path <> '' AND NOT is_outdated
    AND seen_commit <> CASE side WHEN 'new' THEN @head::text ELSE @merge_base::text END
ORDER BY seq LIMIT @page_size::int;

-- name: PlacePullThread :execrows
-- Where the lines of a thread are in a later commit, unless another job looked since.
UPDATE git.pull_threads SET seen_commit = @seen_commit, seen_start_line = @seen_start_line, seen_line = @seen_line, is_outdated = @is_outdated
WHERE org_id = @org_id AND id = @id AND seen_commit = @was AND NOT is_outdated;

-- name: ErasePullCommentsOfRepository :execrows
-- A batch of the comments of one repository, for its purge.
DELETE FROM git.pull_comments
WHERE git.pull_comments.org_id = @org_id::uuid AND git.pull_comments.id IN (
    SELECT c.id FROM git.pull_comments c WHERE c.org_id = @org_id::uuid AND c.repository_id = @repository_id::uuid ORDER BY c.id LIMIT @batch::int
);

-- name: ErasePullThreadsOfRepository :execrows
-- A batch of the threads of one repository, for its purge; the comments are gone first.
DELETE FROM git.pull_threads
WHERE git.pull_threads.org_id = @org_id::uuid AND git.pull_threads.id IN (
    SELECT t.id FROM git.pull_threads t WHERE t.org_id = @org_id::uuid AND t.repository_id = @repository_id::uuid ORDER BY t.id LIMIT @batch::int
);

-- name: ErasePullComments :execrows
-- A batch of an Organization's comments, for its deletion.
DELETE FROM git.pull_comments
WHERE git.pull_comments.org_id = @org_id::uuid AND git.pull_comments.id IN (
    SELECT c.id FROM git.pull_comments c WHERE c.org_id = @org_id::uuid ORDER BY c.id LIMIT @batch::int
);

-- name: ErasePullThreads :execrows
-- A batch of an Organization's threads, for its deletion; the comments are gone first.
DELETE FROM git.pull_threads
WHERE git.pull_threads.org_id = @org_id::uuid AND git.pull_threads.id IN (
    SELECT t.id FROM git.pull_threads t WHERE t.org_id = @org_id::uuid ORDER BY t.id LIMIT @batch::int
);
