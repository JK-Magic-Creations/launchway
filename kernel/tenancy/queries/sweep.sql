-- name: SweepBatch :one
-- Removes one batch of the bound Organization's rows from one table; how many it removed.
SELECT kernel.sweep_batch(@schema_name::text, @table_name::text, @batch_size::int)::bigint AS removed;
