-- name: InsertEntry :exec
-- One fact of one Organization, written by the transaction of the change it records. The sum is the one the writer computed over
-- the canonical form of the entry. The partition is chosen by txn_at, which the database sets to the start of the transaction.
INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts, entry_sum)
VALUES (@org_id, @id, @happened_at, @topic, @outcome, @actor_kind, sqlc.narg('actor_ref'), sqlc.narg('on_behalf_ref'), @via, sqlc.narg('token_ref'), sqlc.narg('operation'), sqlc.narg('request'), @target_topic, @target_id, @facts::jsonb, @entry_sum);

-- name: ListEntries :many
-- The trail of one Organization, newest first: the page of the stretch from just below before_id down to edge_id that ScanEdge
-- found, so a page reads at most scan_size entries of the key whatever the window. The bounds on txn_at let the database leave
-- out the months that cannot hold an answer.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND id < @before_id::uuid AND id >= @edge_id::uuid AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfTarget :many
-- One thing's history: every entry about it, newest first: the page of the stretch from just below before_id down to edge_id that ScanEdgeOfTarget found.
-- The value and the bounds on the id are written as two comparisons of rows, (value, id), which the index that starts with
-- (org_id, value, id) starts and stops at, so it reads only the entries of the value between the bounds; nothing in them allows
-- another value. The order names target_id first, so that only the index that starts with
-- (org_id, target_id, id) gives the rows in order without a sort; the stretch holds at most scan_size entries of the value, so the
-- page reads no more than that, whatever the window.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND (target_id, id) < (@target_id::uuid, @before_id::uuid) AND (target_id, id) >= (@target_id::uuid, @edge_id::uuid)
  AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY target_id DESC, id DESC
LIMIT @page_size::int;

-- name: ScanEdgeOfTarget :one
-- How far down the index of target_id one page may look: the lowest id of the next scan_size entries of the value below before_id
-- and from low_id up, and how many there are (fewer than scan_size means the stretch reaches low_id). The two comparisons of rows
-- are where that index starts and stops, so it reads only entries of the value between the bounds, and no condition on anything
-- else, so no entry is read and then thrown away. The bounds on the
-- id come from the window (see records.idBounds); the window itself is applied by the page.
SELECT coalesce((array_agg(s.id ORDER BY s.id))[1], '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS edge_id, count(*)::int AS scanned
FROM (
    SELECT e.id FROM kernel.record_entries e
    WHERE e.org_id = @org_id AND (e.target_id, e.id) < (@target_id::uuid, @before_id::uuid) AND (e.target_id, e.id) >= (@target_id::uuid, @low_id::uuid)
    ORDER BY e.target_id DESC, e.id DESC
    LIMIT @scan_size::int
) s;

-- name: ListEntriesOfActor :many
-- One principal's actions, newest first: the page of the stretch from just below before_id down to edge_id that ScanEdgeOfActor found.
-- The value and the bounds on the id are written as two comparisons of rows, (value, id), which the index that starts with
-- (org_id, value, id) starts and stops at, so it reads only the entries of the value between the bounds; nothing in them allows
-- another value. The order names actor_ref first, so that only the index that starts with
-- (org_id, actor_ref, id) gives the rows in order without a sort; the stretch holds at most scan_size entries of the value, so the
-- page reads no more than that, whatever the window.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND (actor_ref, id) < (@actor_ref::uuid, @before_id::uuid) AND (actor_ref, id) >= (@actor_ref::uuid, @edge_id::uuid)
  AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY actor_ref DESC, id DESC
LIMIT @page_size::int;

-- name: ScanEdgeOfActor :one
-- How far down the index of actor_ref one page may look: the lowest id of the next scan_size entries of the value below before_id
-- and from low_id up, and how many there are (fewer than scan_size means the stretch reaches low_id). The two comparisons of rows
-- are where that index starts and stops, so it reads only entries of the value between the bounds, and no condition on anything
-- else, so no entry is read and then thrown away. The bounds on the
-- id come from the window (see records.idBounds); the window itself is applied by the page.
SELECT coalesce((array_agg(s.id ORDER BY s.id))[1], '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS edge_id, count(*)::int AS scanned
FROM (
    SELECT e.id FROM kernel.record_entries e
    WHERE e.org_id = @org_id AND (e.actor_ref, e.id) < (@actor_ref::uuid, @before_id::uuid) AND (e.actor_ref, e.id) >= (@actor_ref::uuid, @low_id::uuid)
    ORDER BY e.actor_ref DESC, e.id DESC
    LIMIT @scan_size::int
) s;

-- name: ListEntriesOfKind :many
-- Every entry of one topic, newest first: the page of the stretch from just below before_id down to edge_id that ScanEdgeOfKind found.
-- The value and the bounds on the id are written as two comparisons of rows, (value, id), which the index that starts with
-- (org_id, value, id) starts and stops at, so it reads only the entries of the value between the bounds; nothing in them allows
-- another value. The order names topic first, so that only the index that starts with
-- (org_id, topic, id) gives the rows in order without a sort; the stretch holds at most scan_size entries of the value, so the
-- page reads no more than that, whatever the window.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND (topic, id) < (@topic::text, @before_id::uuid) AND (topic, id) >= (@topic::text, @edge_id::uuid)
  AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY topic DESC, id DESC
LIMIT @page_size::int;

-- name: ScanEdgeOfKind :one
-- How far down the index of topic one page may look: the lowest id of the next scan_size entries of the value below before_id
-- and from low_id up, and how many there are (fewer than scan_size means the stretch reaches low_id). The two comparisons of rows
-- are where that index starts and stops, so it reads only entries of the value between the bounds, and no condition on anything
-- else, so no entry is read and then thrown away. The bounds on the
-- id come from the window (see records.idBounds); the window itself is applied by the page.
SELECT coalesce((array_agg(s.id ORDER BY s.id))[1], '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS edge_id, count(*)::int AS scanned
FROM (
    SELECT e.id FROM kernel.record_entries e
    WHERE e.org_id = @org_id AND (e.topic, e.id) < (@topic::text, @before_id::uuid) AND (e.topic, e.id) >= (@topic::text, @low_id::uuid)
    ORDER BY e.topic DESC, e.id DESC
    LIMIT @scan_size::int
) s;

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
-- How far down the key one page may look: the lowest id of the next scan_size entries below before_id and from low_id up, and how
-- many there are (fewer than scan_size means the stretch reaches low_id). It reads the key only, with no condition on anything
-- else, so no entry is read and then thrown away; the bounds on the id come from the window, which the page applies.
SELECT coalesce((array_agg(s.id ORDER BY s.id))[1], '00000000-0000-0000-0000-000000000000'::uuid)::uuid AS edge_id, count(*)::int AS scanned
FROM (
    SELECT e.id FROM kernel.record_entries e
    WHERE e.org_id = @org_id AND e.id < @before_id::uuid AND e.id >= @low_id::uuid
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

-- name: PlanByIndex :exec
-- Holds the planner of this transaction to the indexes for the reads of the trail that follow: a scan of a whole table, a scan by
-- bitmap and a sort are turned off, so the only plan left for a stretch or a page is the walk of the index its order names, which
-- starts and stops at its bounds. Without it the planner may choose, for a common value with fresh statistics, to read every entry
-- of the months and sort them. It lasts to the end of the transaction or to PlanFreely.
SELECT set_config('enable_seqscan', 'off', true), set_config('enable_bitmapscan', 'off', true), set_config('enable_sort', 'off', true);

-- name: PlanFreely :exec
-- Gives the planner of this transaction back its choices after the reads of the trail.
SELECT set_config('enable_seqscan', 'on', true), set_config('enable_bitmapscan', 'on', true), set_config('enable_sort', 'on', true);
