-- name: InsertEntry :exec
-- One fact of one Organization, written by the transaction of the change it records. The sum is the one the writer computed over
-- the canonical form of the entry. The partition is chosen by txn_at, which the database sets to the start of the transaction.
INSERT INTO kernel.record_entries (org_id, id, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts, entry_sum)
VALUES (@org_id, @id, @happened_at, @topic, @outcome, @actor_kind, sqlc.narg('actor_ref'), sqlc.narg('on_behalf_ref'), @via, sqlc.narg('token_ref'), sqlc.narg('delegation_ref'), sqlc.narg('operation'), sqlc.narg('request'), @target_topic, @target_id, @facts::jsonb, @entry_sum);

-- name: ListEntries :many
-- One month of an Organization's trail, newest first by the ledger's recording time, below the cursor (record_entries_org_id_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned: the read starts at the
-- cursor, stops at from_at or after page_size rows. The Go code gives the bounds of one month at a time, so one partition is read.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfKind :many
-- One month of an Organization's trail of one kind (record_entries_org_id_topic_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned: the read starts at the
-- cursor, stops at from_at or after page_size rows. The Go code gives the bounds of one month at a time, so one partition is read.
-- The filter is written as kind = ANY (one kind), not kind = value, and the order names the kind: the planner then cannot take the
-- kind for a constant and drop it from the order, so no index but this one gives the order, and it cannot read the time index and
-- throw away the other kinds (which reads every entry of the month when its statistics call the kind common); its estimate of
-- the kind's rows is the one of kind = value. The three other filters are written the same.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id
  AND topic = ANY (ARRAY[@topic::text]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY topic DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfActor :many
-- One month of an Organization's trail of one actor (record_entries_org_id_actor_ref_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned: the read starts at the
-- cursor, stops at from_at or after page_size rows. The Go code gives the bounds of one month at a time, so one partition is read.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id
  AND actor_ref = ANY (ARRAY[@actor_ref::uuid]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY actor_ref DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfTarget :many
-- One month of an Organization's trail of one thing (record_entries_org_id_target_id_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned: the read starts at the
-- cursor, stops at from_at or after page_size rows. The Go code gives the bounds of one month at a time, so one partition is read.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id
  AND target_id = ANY (ARRAY[@target_id::uuid]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY target_id DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListEntriesOfRequest :many
-- One month of what one request wrote to an Organization's trail (record_entries_org_id_request_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned: the read starts at the
-- cursor, stops at from_at or after page_size rows. The Go code gives the bounds of one month at a time, so one partition is read.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id
  AND request = ANY (ARRAY[@request::text]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY request DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: GetEntry :one
-- One entry of one Organization by its id in the window: one statement, a probe of the primary key of each month of the window
-- (the months outside it are not read). Nothing about the month is worked out from the id. The id is written as id = ANY (one
-- id) and ordered by: the planner then cannot take it for a constant, only the key gives the order, and without statistics
-- (when it costs every index of a month the same) it does not walk the month's time index instead.
SELECT org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, on_behalf_ref, via, token_ref, delegation_ref, operation, request, target_topic, target_id, facts::text AS facts, private_commit, entry_sum
FROM kernel.record_entries
WHERE org_id = @org_id AND id = ANY (ARRAY[@id::uuid]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
ORDER BY id
LIMIT 1;

-- name: GetPrivate :one
-- The sealed private fields of one entry, in the entry's month (the side row carries the entry's txn_at), and whose they are.
SELECT subject_ref, fields_sealed
FROM kernel.record_private
WHERE org_id = @org_id AND id = @id AND txn_at = @txn_at;
