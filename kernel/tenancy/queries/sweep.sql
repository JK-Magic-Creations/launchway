-- name: SweepBatch :one
-- Removes one batch of the bound Organization's rows from one table; how many it removed.
SELECT kernel.sweep_batch(@schema_name::text, @table_name::text, @batch_size::int)::bigint AS removed;

-- name: LedgerHoldsRows :one
-- Whether the bound Organization still has rows in the ledger, the tables that only grow and are erased when it is deleted: the
-- sweep removes them on the erase login, and a cell that has no erase pool asks this before it would call a deletion finished.
-- The tables are the ones setup.AppendOnly marks erased; a test holds this query to that list.
SELECT (EXISTS (SELECT 1 FROM kernel.record_entries e WHERE e.org_id = @org::uuid)
    OR EXISTS (SELECT 1 FROM kernel.record_private p WHERE p.org_id = @org::uuid))::boolean AS holds;
