-- name: StorageWanted :exec
-- The repository is asked to be made: preparing from now, whatever it was.
INSERT INTO git.repository_storage (org_id, repository_id, state, reason, since)
VALUES (@org_id, @repository_id, 'preparing', '', @at)
ON CONFLICT (org_id, repository_id) DO UPDATE SET state = 'preparing', reason = '', since = EXCLUDED.since;

-- name: StorageFailed :exec
UPDATE git.repository_storage SET state = 'failed', reason = @reason, since = @at
WHERE org_id = @org_id AND repository_id = @repository_id;

-- name: StorageMade :exec
DELETE FROM git.repository_storage WHERE org_id = @org_id AND repository_id = @repository_id;

-- name: StorageOf :many
-- The rows of the repositories named: one with no row is made.
SELECT repository_id, state, reason, since FROM git.repository_storage WHERE org_id = @org_id AND repository_id = ANY(@ids::uuid[]);
