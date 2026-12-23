-- name: InsertOrganization :one
INSERT INTO kernel.organizations (id, slug, home_cell)
VALUES (@id, @slug, @home_cell)
RETURNING *;

-- name: GetOrganizationByID :one
SELECT * FROM kernel.organizations WHERE id = @id;

-- name: GetOrganizationBySlug :one
SELECT * FROM kernel.organizations WHERE slug = @slug;

-- name: ListOrganizations :many
-- Keyset paging in id order (ids are time-ordered), so the last page is as cheap as the first and nothing is counted.
-- Every state has the one walk; a single state has its own query (ListSuspendedOrganizations and the others), because one
-- query with an optional filter cannot use an index for both.
SELECT *
FROM kernel.organizations
WHERE home_cell = @home_cell AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListActiveOrganizations :many
-- The same walk over the Organizations in one state. Each state has a query of its own, with the state written in it, so the
-- database can use the index of the states that are not active even when it plans without knowing the values it is run with.
SELECT *
FROM kernel.organizations
WHERE home_cell = @home_cell AND state = 'active' AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListSuspendedOrganizations :many
-- The same walk over the Organizations in one state. Each state has a query of its own, with the state written in it, so the
-- database can use the index of the states that are not active even when it plans without knowing the values it is run with.
SELECT *
FROM kernel.organizations
WHERE home_cell = @home_cell AND state = 'suspended' AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListDeletingOrganizations :many
-- The same walk over the Organizations in one state. Each state has a query of its own, with the state written in it, so the
-- database can use the index of the states that are not active even when it plans without knowing the values it is run with.
SELECT *
FROM kernel.organizations
WHERE home_cell = @home_cell AND state = 'deleting' AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: ListDeletedOrganizations :many
-- The same walk over the Organizations in one state. Each state has a query of its own, with the state written in it, so the
-- database can use the index of the states that are not active even when it plans without knowing the values it is run with.
SELECT *
FROM kernel.organizations
WHERE home_cell = @home_cell AND state = 'deleted' AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;

-- name: TransitionOrganization :one
-- One step along the line of states. The table's guard trigger sets previous_state and refuses any step that is not on the
-- line, even if this query were wrong; the transition CHECK refuses it a second time. The step to deleting writes the names of
-- the cell's participants of the deletion (erasers); every other step passes none and leaves them as they are, and the trigger
-- refuses them anywhere else.
UPDATE kernel.organizations
SET state = @to_state::text, erasers = coalesce(sqlc.narg('erasers')::text[], erasers), updated_at = now()
WHERE id = @id AND home_cell = @home_cell AND state = ANY(@from_states::text[])
RETURNING *;

-- name: LockOrganizationForChange :exec
-- Takes the Organization's lock exclusively for the rest of the transaction: a state change waits for the writers already
-- running (they hold it shared) and every writer after it sees the new state.
SELECT pg_advisory_xact_lock(hashtextextended('launchway.organization:' || (@id::uuid)::text, 0));

-- name: BindOrganization :one
-- Binds the transaction to the Organization (the one statement that does, with BindOrganizationForWrite) and says what
-- state it is in and which cell it lives in. It also marks whether the transaction is a unit of work ('on' or '') and which
-- tables behind the wall are its bookkeeping, which the check at commit reads (kernel.unit_commit). No row, no binding: an
-- Organization that does not exist is never bound. This is the door for reading: no lock.
SELECT set_config('launchway.org', o.id::text, true)::text AS bound, o.state, o.home_cell,
    set_config('launchway.unit', @unit::text, true)::text AS unit, set_config('launchway.unit_kept', @kept::text, true)::text AS kept
FROM kernel.organizations o
WHERE o.id = @id;

-- name: BindOrganizationForWrite :one
-- The door for writing, in one round trip: binds, holds the Organization's state still (see kernel.bind_for_write), marks a
-- unit of work and its bookkeeping as BindOrganization does, and says what state (read under the lock) and cell (which never
-- changes) it is in. No row, no binding.
SELECT kernel.bind_for_write('launchway.org', @id::uuid)::text AS state, o.home_cell,
    set_config('launchway.unit', @unit::text, true)::text AS unit, set_config('launchway.unit_kept', @kept::text, true)::text AS kept
FROM kernel.organizations o
WHERE o.id = @id::uuid;

-- name: ReserveSlug :exec
-- Adds a word to the reserved list, or leaves it as it is.
INSERT INTO kernel.reserved_slugs (id, word, reason) VALUES (@id, @word, @reason) ON CONFLICT (word) DO NOTHING;

-- name: ReservedSlugs :many
SELECT word FROM kernel.reserved_slugs ORDER BY word;

-- name: FindCreateKey :many
-- The unexpired key of this principal, if there is one.
SELECT organization_id, slug FROM kernel.organization_create_keys
WHERE principal_ref = @principal_ref AND idem_key = @idem_key AND expires_at > @now::timestamptz;

-- name: InsertCreateKey :exec
INSERT INTO kernel.organization_create_keys (id, principal_ref, idem_key, organization_id, slug, expires_at)
VALUES (@id, @principal_ref, @idem_key, @organization_id, @slug, @expires_at);

-- name: DeleteExpiredCreateKey :exec
-- A key that expired is replaced by a new request that uses it: the old row is removed first, in the same transaction.
DELETE FROM kernel.organization_create_keys WHERE principal_ref = @principal_ref AND idem_key = @idem_key AND expires_at <= @now::timestamptz;

-- name: ClearExpiredCreateKeys :one
-- The entry point the jobs part will schedule: removes one batch of expired keys, and says how many.
WITH gone AS (
    DELETE FROM kernel.organization_create_keys
    WHERE id IN (
        SELECT k.id FROM kernel.organization_create_keys k WHERE k.expires_at <= @now::timestamptz ORDER BY k.expires_at LIMIT @batch_size::int)
    RETURNING 1
)
SELECT count(*)::bigint AS removed FROM gone;

-- name: ClearCreateKeysOfOrganization :exec
DELETE FROM kernel.organization_create_keys WHERE organization_id = @organization_id;

-- name: InsertCellEntry :exec
-- One record of the installation's own work, written by the transaction of the work. The sum is the one the writer computed
-- over the canonical form of the entry.
INSERT INTO kernel.cell_entries (id, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts, entry_sum)
VALUES (@id, @happened_at, @cell, @topic, @actor_kind, sqlc.narg('operator_ref'), sqlc.narg('subject_org_id'), @facts::jsonb, @entry_sum);

-- name: ListCellEntries :many
-- The installation's trail after one id, oldest first by id (ids are time-ordered): for the operator's own tools and the tests.
SELECT id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts::text AS facts, entry_sum
FROM kernel.cell_entries WHERE id > @after_id::uuid ORDER BY id LIMIT @page_size::int;

-- name: MarkHousekeeping :exec
-- Marks the transaction as housekeeping, which records nothing: the database then refuses any change that must be recorded
-- (kernel.refuse_unrecorded).
SELECT set_config('launchway.housekeep', 'on', true);

-- name: ListCellEntriesNewest :many
-- One month of the installation's trail, newest first by the ledger's recording time, below the cursor (cell_entries_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned; the caller gives the bounds
-- of one month at a time, so one partition is read.
SELECT id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts::text AS facts, entry_sum
FROM kernel.cell_entries
WHERE txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListCellEntriesOfKind :many
-- One month of the installation's trail of one kind (cell_entries_topic_txn_at_id_idx). The filter is written as kind = ANY (one
-- kind) and the order names it, so no other index gives the order (see ListEntriesOfKind of the records part); the operator and
-- Organization filters are written the same.
-- Every predicate and the order are inside the index named, so the rows read are the rows returned; the caller gives the bounds
-- of one month at a time, so one partition is read.
SELECT id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts::text AS facts, entry_sum
FROM kernel.cell_entries
WHERE topic = ANY (ARRAY[@topic::text]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY topic DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListCellEntriesOfOperator :many
-- One month of the installation's trail of one operator (cell_entries_operator_ref_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned; the caller gives the bounds
-- of one month at a time, so one partition is read.
SELECT id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts::text AS facts, entry_sum
FROM kernel.cell_entries
WHERE operator_ref = ANY (ARRAY[@operator_ref::uuid]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY operator_ref DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: ListCellEntriesOfOrganization :many
-- One month of the installation's trail about one Organization (cell_entries_subject_org_id_txn_at_id_idx).
-- Every predicate and the order are inside the index named, so the rows read are the rows returned; the caller gives the bounds
-- of one month at a time, so one partition is read.
SELECT id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts::text AS facts, entry_sum
FROM kernel.cell_entries
WHERE subject_org_id = ANY (ARRAY[@subject_org_id::uuid]) AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz
  AND (txn_at, id) < (@cursor_at::timestamptz, @cursor_id::uuid)
ORDER BY subject_org_id DESC, txn_at DESC, id DESC
LIMIT @page_size::int;

-- name: GetCellEntry :one
-- One entry of the installation's trail by its id, in one month: the caller probes each month of the searchable window in turn.
SELECT id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts::text AS facts, entry_sum
FROM kernel.cell_entries
WHERE id = @id AND txn_at >= @from_at::timestamptz AND txn_at < @until_at::timestamptz;

-- name: ListHomeCells :many
-- The cells that Organizations of the database live in, for the host's command that must account for every key there is.
SELECT DISTINCT home_cell FROM kernel.organizations ORDER BY home_cell LIMIT 1000;
