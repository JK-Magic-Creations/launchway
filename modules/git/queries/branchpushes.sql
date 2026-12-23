-- name: RecordBranchPush :exec
-- Who pushed a branch last and what they left it at. A push of the same Organization that is recorded waits for the one before it, at the counter of
-- pushes, so two never wait for each other here. Nothing is kept for a repository that is gone.
INSERT INTO git.branch_pushes (org_id, id, repository_id, branch, commit, actor_kind, actor, pushed_at)
SELECT r.org_id, @id::uuid, r.id, @branch::text, @commit::text, @actor_kind::text, @actor::uuid, @now::timestamptz
FROM git.repositories r WHERE r.org_id = @org_id AND r.id = @repository_id
ON CONFLICT (org_id, repository_id, branch) DO UPDATE SET commit = excluded.commit, actor_kind = excluded.actor_kind, actor = excluded.actor, pushed_at = excluded.pushed_at;

-- name: ForgetBranchPush :exec
-- A branch that was deleted has no last push.
DELETE FROM git.branch_pushes WHERE org_id = @org_id AND repository_id = @repository_id AND branch = @branch;

-- name: BranchPusher :one
-- Who pushed a branch last, when that push left it at the commit; no row when it is not known who did.
SELECT actor_kind, actor FROM git.branch_pushes
WHERE org_id = @org_id AND repository_id = @repository_id AND branch = @branch AND commit = @commit;

-- name: EraseBranchPushesOfRepository :execrows
-- A batch of the last pushes of a repository that is being purged.
DELETE FROM git.branch_pushes WHERE (org_id, id) IN
    (SELECT v.org_id, v.id FROM git.branch_pushes v WHERE v.org_id = @org_id AND v.repository_id = @repository_id LIMIT @batch::int);

-- name: EraseBranchPushes :execrows
-- A batch of the last pushes of an Organization that is being erased.
DELETE FROM git.branch_pushes WHERE (org_id, id) IN (SELECT v.org_id, v.id FROM git.branch_pushes v WHERE v.org_id = @org_id LIMIT @batch::int);
