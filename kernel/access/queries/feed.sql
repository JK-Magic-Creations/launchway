-- name: InsertFeedRow :exec
-- A row of the feed, written in the transaction that ends the session or the sessions it names, with that transaction's id.
INSERT INTO kernel.access_feed (id, kind, session_id, operator_id, txid)
VALUES (@id, @kind, @session_id, @operator_id, pg_current_xact_id()::text::int8);

-- name: FeedHorizon :one
-- The reading transaction's snapshot: its xmin (every transaction it does not see has an id at or above it) and the database's
-- time. The transaction is REPEATABLE READ, so the reads after this one use the same snapshot.
SELECT pg_snapshot_xmin(pg_current_snapshot())::text::int8 AS xmin, now()::timestamptz AS now;

-- name: ReadFeed :many
-- The rows after the key (after_txid, after_id), in the order of the transactions that wrote them: at most row_limit.
SELECT id, txid, kind, session_id, operator_id
FROM kernel.access_feed
WHERE txid > @after_txid OR (txid = @after_txid AND id > @after_id)
ORDER BY txid, id
LIMIT @row_limit;
