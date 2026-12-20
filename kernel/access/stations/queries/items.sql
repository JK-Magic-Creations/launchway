-- name: EnqueueItem :exec
-- A new item queued for a pool of the Organization, claimable from now.
INSERT INTO kernel.station_items (org_id, id, pool_id, topic, subject, labels, due_at, max_attempts)
VALUES (@org_id, @id, @pool_id, @topic, @subject, @labels, @now, @max_attempts);

-- name: ClaimItems :many
-- The claim of a Station, in one statement: at most want items of the Station's pool whose labels the Station's cover, queued or
-- with a lease that has ended, oldest due first, skipping the rows another transaction holds. Each gets a fence one larger and a
-- lease to lease_until; an item whose lease ended with no claim left is failed as lost in the same statement, under a larger
-- fence, and returned with state failed so the caller drops it. A revoked Station claims nothing.
-- The Station's pool and labels are read once, before the scan, so the scan is an ordered range of the pool's index that stops at
-- the first want rows it can lock; the Station's row is read, not locked.
-- The rows to take are chosen in a materialized step, which the update reads: a subquery joined to the update can be run again for
-- each row the update visits, and each run takes its own want rows, so more than want would be claimed.
WITH c AS MATERIALIZED (
    SELECT q.org_id, q.id, (q.state = 'leased' AND q.attempts >= q.max_attempts) AS lost
    FROM kernel.station_items q
    WHERE q.org_id = @org_id
        AND q.pool_id = (SELECT s.pool_id FROM kernel.stations s WHERE s.org_id = @org_id AND s.id = @station_id AND s.revoked_at IS NULL)
        AND q.state IN ('queued', 'leased') AND q.due_at <= @now
        AND q.labels <@ (SELECT s.labels FROM kernel.stations s WHERE s.org_id = @org_id AND s.id = @station_id)
    ORDER BY q.due_at
    LIMIT @want
    FOR UPDATE SKIP LOCKED
)
UPDATE kernel.station_items i SET
    fence = i.fence + 1,
    state = CASE WHEN c.lost THEN 'failed' ELSE 'leased' END,
    station_id = CASE WHEN c.lost THEN NULL ELSE @station_id::uuid END,
    lease_expires_at = CASE WHEN c.lost THEN NULL ELSE @lease_until::timestamptz END,
    due_at = CASE WHEN c.lost THEN i.due_at ELSE @lease_until::timestamptz END,
    attempts = CASE WHEN c.lost THEN i.attempts ELSE i.attempts + 1 END,
    outcome = CASE WHEN c.lost THEN 'lost' END,
    finished_at = CASE WHEN c.lost THEN @now::timestamptz END
FROM c
WHERE i.org_id = c.org_id AND i.id = c.id
RETURNING i.id, i.topic, i.subject, i.state, i.fence, i.attempts, i.lease_expires_at;

-- name: RenewLease :one
-- Extends the lease of an item the Station holds under this fence; it never shortens one. The fence is the judge, not the time: a lease that ended and
-- that no other Station has claimed yet is still the holder's.
UPDATE kernel.station_items SET lease_expires_at = GREATEST(lease_expires_at, @lease_until::timestamptz), due_at = GREATEST(due_at, @lease_until::timestamptz)
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'leased' AND station_id = @station_id
RETURNING lease_expires_at;

-- name: FinishItem :execrows
-- Finishes an item the Station holds under this fence, once, with its outcome and result code.
UPDATE kernel.station_items SET state = @outcome::text, outcome = @outcome::text, result_code = @result_code, finished_at = @now::timestamptz,
    lease_expires_at = NULL
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'leased' AND station_id = @station_id;

-- name: ReleaseItem :execrows
-- Hands back an item the Station holds under this fence: queued again from now, the claim not counted.
UPDATE kernel.station_items SET state = 'queued', station_id = NULL, lease_expires_at = NULL, due_at = @now::timestamptz,
    attempts = attempts - 1
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'leased' AND station_id = @station_id AND begun_at IS NULL;

-- name: BeginItem :execrows
-- Marks an item the Station holds under this fence as begun, once: from then on it is not handed back.
UPDATE kernel.station_items SET begun_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id AND fence = @fence AND state = 'leased' AND station_id = @station_id AND begun_at IS NULL;

-- name: ReleaseStationItems :execrows
-- Makes every item a Station holds claimable now, as when it is revoked; each claim counts. The fence grows at once, so the Station's
-- renewal, finish and hand-back are refused from here on, whoever claims the item next. An item that was begun is not offered again:
-- FailBegunStationItems fails it first.
UPDATE kernel.station_items SET due_at = @now::timestamptz, fence = fence + 1
WHERE org_id = @org_id AND state = 'leased' AND station_id = @station_id AND due_at > @now::timestamptz AND begun_at IS NULL;

-- name: FailBegunStationItems :execrows
-- Fails as lost, with the result code station_revoked, every item a revoked Station began and did not finish, whether or not its lease
-- ended: its work may have had effects and is not run again. The fence grows, so the Station's later writes are refused. The module is
-- told by the lost hand-off.
UPDATE kernel.station_items SET state = 'failed', outcome = 'lost', result_code = 'station_revoked', finished_at = @now::timestamptz,
    lease_expires_at = NULL, station_id = NULL, fence = fence + 1
WHERE org_id = @org_id AND state = 'leased' AND station_id = @station_id AND begun_at IS NOT NULL;

-- name: GetItem :one
-- An item of the Organization: its state, holder, fence and result.
SELECT id, pool_id, topic, subject, state, fence, station_id, lease_expires_at, attempts, max_attempts, outcome, result_code, finished_at, begun_at
FROM kernel.station_items WHERE org_id = @org_id AND id = @id;

-- name: SweepFinished :execrows
-- Removes at most batch items of the Organization that finished before the time given, oldest first.
DELETE FROM kernel.station_items WHERE (org_id, id) IN (
    SELECT f.org_id, f.id FROM kernel.station_items f WHERE f.org_id = @org_id AND f.finished_at < @before ORDER BY f.finished_at LIMIT @batch
);

-- name: TouchSeen :exec
-- Notes that a Station was seen now, unless it was noted since the time given: at most one write a period for each Station.
INSERT INTO kernel.station_seen (org_id, id, seen_at) VALUES (@org_id, @id, @now)
ON CONFLICT (org_id, id) DO UPDATE SET seen_at = excluded.seen_at WHERE kernel.station_seen.seen_at < @stale_before;

-- name: CancelItem :execrows
-- Makes a queued or leased item final as failed with a result code of its own, and grows its fence: the holder's renewal and finish
-- name the old fence and are refused. An item already final is not changed.
UPDATE kernel.station_items SET state = 'failed', outcome = 'failed', result_code = @result_code, finished_at = @now::timestamptz,
    lease_expires_at = NULL, station_id = NULL, fence = fence + 1
WHERE org_id = @org_id AND id = @id AND state IN ('queued', 'leased');

-- name: NotifyLost :many
-- Hands on at most batch items of the Organization that a claim failed as lost, of the topics given, that no job has been queued for: in
-- one statement, each gets its lost_notified_at now, and the rows are returned for the job each one is queued for. The rows are taken
-- FOR UPDATE SKIP LOCKED, so two runs never hand the same item on; a unit that rolls back hands on none.
-- The rows are chosen in a materialized step, for the reason the claim gives.
WITH n AS MATERIALIZED (
    SELECT q.org_id, q.id FROM kernel.station_items q
    WHERE q.org_id = @org_id AND q.state = 'failed' AND q.outcome = 'lost' AND q.lost_notified_at IS NULL AND q.topic = ANY(@topics::text[])
    ORDER BY q.finished_at
    LIMIT @batch
    FOR UPDATE SKIP LOCKED
)
UPDATE kernel.station_items i SET lost_notified_at = @now::timestamptz
FROM n
WHERE i.org_id = n.org_id AND i.id = n.id
RETURNING i.id, i.topic, i.subject, i.attempts, i.fence, i.result_code;
