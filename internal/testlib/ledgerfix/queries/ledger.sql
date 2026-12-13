-- name: BindOrganization :exec
-- Binds the owner's transaction to one Organization, as the tenancy part binds the application's, so the wall lets the rows below in.
SELECT set_config('launchway.org', @org_id::text, true);

-- name: InsertEntryAt :exec
-- Writes an entry of the ledger as of a month the test chooses (txn_at), with a commitment to private fields when it has one: what
-- the application cannot do, which inserts at the time of its transaction and has no writer of private fields yet.
INSERT INTO kernel.record_entries (org_id, id, txn_at, happened_at, topic, outcome, actor_kind, actor_ref, via, operation, request, target_topic, target_id, facts, private_commit, entry_sum)
VALUES (@org_id, @id, @txn_at, @happened_at, @topic, 'succeeded', @actor_kind, sqlc.narg('actor_ref')::uuid, @via, sqlc.narg('operation')::text, sqlc.narg('request')::text,
        @target_topic, @target_id, @facts::jsonb, sqlc.narg('private_commit')::bytea, @entry_sum);

-- name: InsertPrivateAt :exec
-- Writes the sealed side row of an entry, in the entry's month.
INSERT INTO kernel.record_private (org_id, id, txn_at, subject_ref, fields_sealed)
VALUES (@org_id, @id, @txn_at, sqlc.narg('subject_ref')::uuid, @fields_sealed);

-- name: InsertCellEntryAt :exec
-- Writes an entry of the installation's trail as of a month the test chooses.
INSERT INTO kernel.cell_entries (id, txn_at, happened_at, cell, topic, actor_kind, operator_ref, subject_org_id, facts, entry_sum)
VALUES (@id, @txn_at, @happened_at, @cell, @topic, @actor_kind, sqlc.narg('operator_ref')::uuid, sqlc.narg('subject_org_id')::uuid, @facts::jsonb, @entry_sum);
