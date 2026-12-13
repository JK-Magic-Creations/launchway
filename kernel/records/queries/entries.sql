-- name: InsertEntry :exec
-- One fact of one Organization, written by the transaction of the change it records. The sum is the one the writer computed over
-- the canonical form of the entry. The partition is chosen by txn_at, which the database sets to the start of the transaction.
INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts, entry_sum)
VALUES (@org_id, @id, @happened_at, @topic, @outcome, @actor_kind, sqlc.narg('actor_ref'), sqlc.narg('on_behalf_ref'), @via, sqlc.narg('token_ref'), sqlc.narg('operation'), sqlc.narg('request'), @target_topic, @target_id, @facts::jsonb, @entry_sum);

-- name: ListEntries :many
-- The trail of one Organization, newest first, a page after the last entry seen: the whole trail, by time. The bounds on txn_at
-- let the database leave out the months that cannot hold an answer.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfTarget :many
-- One thing's history: every entry about it, newest first, a page after the last seen.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND target_id = @target_id AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfActor :many
-- One principal's actions, newest first, a page after the last seen.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND actor_ref = @actor_ref AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfKind :many
-- Every entry of one topic, newest first, a page after the last seen.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND topic = @topic AND id < @before_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfRequest :many
-- Every entry one request wrote, newest first, among the entries from just below before_id down to edge_id (both bounds on the key):
-- no index leads with the request, so a page looks at no more entries than the scan that found edge_id (ScanEdge) counted.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND id < @before_id::uuid AND id >= @edge_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND request = @request::text
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ScanEdge :one
-- How far down the trail one page of a filter that no index leads with may look: the lowest id of the next scan_size entries below
-- before_id in the window, and how many there are (fewer than scan_size means the window ends there). It reads the key only.
SELECT coalesce((array_agg(s.id ORDER BY s.id))[1], '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS edge_id, count(*)::int AS scanned
FROM (
    SELECT e.id FROM kernel.record_entries e
    WHERE e.org_id = @org_id AND e.id < @before_id::uuid AND e.txn_at >= @from_at::timestamptz AND e.txn_at < @until_at::timestamptz
    ORDER BY e.id DESC
    LIMIT @scan_size::int
) s;

-- name: GetEntry :one
-- One entry of one Organization by its id. The bounds on txn_at let the database leave out the months that cannot hold it: no
-- transaction began after the entry's id was made, and none is searched before the first month that may be.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND id = @id AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz;

-- name: GetPrivate :one
-- The sealed private fields of one entry, in the entry's month (the side row carries the entry's txn_at), and whose they are.
SELECT subject_ref, fields_sealed
FROM kernel.record_private
WHERE org_id = @org_id AND id = @id AND txn_at = @txn_at;
