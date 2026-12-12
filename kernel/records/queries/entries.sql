-- name: InsertEntry :exec
-- One fact of one Organization, written by the transaction of the change it records. The sum is the one the writer computed over
-- the canonical form of the entry. The partition is chosen by txn_at, which the database sets to the start of the transaction.
INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts, entry_sum)
VALUES (@org_id, @id, @happened_at, @topic, @outcome, @actor_kind, sqlc.narg('actor_ref'), sqlc.narg('on_behalf_ref'), @via, sqlc.narg('token_ref'), sqlc.narg('operation'), sqlc.narg('request'), @target_topic, @target_id, @facts::jsonb, @entry_sum);

-- name: ListEntries :many
-- The trail of one Organization, newest first, a page after the last entry seen: the whole trail, by time. The bounds on txn_at
-- let the database leave out the months that cannot hold an answer.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfTarget :many
-- One thing's history: every entry about it, newest first, a page after the last seen.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND target_id = @target_id AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfActor :many
-- One principal's actions, newest first, a page after the last seen.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND actor_ref = @actor_ref AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfKind :many
-- Every entry of one topic, newest first, a page after the last seen.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND topic = @topic AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;
