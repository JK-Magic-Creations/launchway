-- name: InsertFeedRow :exec
-- A row of the feed, written in the transaction that ends the session or the sessions it names.
INSERT INTO kernel.access_feed (id, kind, session_id, operator_id) VALUES (@id, @kind, @session_id, @operator_id);

-- name: FeedNow :one
-- The database's time at the start of the reading transaction: the next read starts from it.
SELECT now()::timestamptz AS now;

-- name: ReadFeed :many
-- The rows written by transactions that started after since, oldest first: at most row_limit.
SELECT id, txn_at, kind, session_id, operator_id
FROM kernel.access_feed
WHERE txn_at > @since
ORDER BY txn_at, id
LIMIT @row_limit;
