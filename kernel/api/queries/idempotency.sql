-- name: ClaimKey :one
-- Claims a key for the request that is running. A key that is already held (committed by an earlier request and not yet
-- expired, or being held right now by a concurrent one, in which case this statement waits for that transaction to end) returns
-- no row. The row of an expired key is taken over, so an expired key never replays and never blocks a new claim.
INSERT INTO kernel.idempotency_keys (org_id, id, principal_ref, idem_key, operation, created_at, expires_at)
VALUES (@org_id, @id, @principal_ref, @idem_key, @operation, @now, @expires_at)
ON CONFLICT (org_id, principal_ref, idem_key) DO UPDATE
SET id = EXCLUDED.id, operation = EXCLUDED.operation, status = 0, answer_sealed = NULL,
    created_at = EXCLUDED.created_at, expires_at = EXCLUDED.expires_at
WHERE kernel.idempotency_keys.expires_at <= EXCLUDED.created_at
RETURNING id;

-- name: GetKey :one
-- A key that has expired is not there: it never replays.
SELECT id, operation, status, answer_sealed FROM kernel.idempotency_keys
WHERE org_id = @org_id AND principal_ref = @principal_ref AND idem_key = @idem_key AND expires_at > @now;

-- name: CompleteKey :exec
-- Stores the first answer, sealed, under the key claimed by this transaction.
UPDATE kernel.idempotency_keys
SET status = @status, answer_sealed = @answer_sealed
WHERE org_id = @org_id AND id = @id;

-- name: PurgeExpiredKeys :execrows
-- Removes a batch of the Organization's expired keys, the oldest first. A row that another transaction holds is skipped, never
-- waited for, so the job that runs this never queues behind (or in front of) a request.
DELETE FROM kernel.idempotency_keys AS d
WHERE d.org_id = @org_id AND d.id IN (
    SELECT k.id FROM kernel.idempotency_keys k
    WHERE k.org_id = @org_id AND k.expires_at < @now
    ORDER BY k.expires_at
    LIMIT @batch::int
    FOR UPDATE SKIP LOCKED
);
