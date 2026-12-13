-- The statements of the end of a unit of work (kernel/work). None reads or writes a row of any table: they read the catalogue
-- once at start, and at the end of a unit the transaction's own state.

-- name: CountsKept :one
-- Whether the server counts the rows each transaction writes: without it the counts read at the end of a unit are always zero, so
-- the kernel refuses to start rather than pass every unit.
SELECT current_setting('track_counts')::boolean AS kept;

-- name: WalledLeaves :many
-- Every table that holds rows (a plain table or the leaf partition of one) whose table, or the root of whose partition tree, is
-- behind the wall, with the schema and name of that root: a partition writes its own counts, and is judged as the table it is a
-- part of.
SELECT c.oid::bigint AS leaf, rn.nspname::text AS root_schema, r.relname::text AS root_table
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_class r ON r.oid = coalesce(pg_partition_root(c.oid), c.oid)
JOIN pg_catalog.pg_namespace rn ON rn.oid = r.relnamespace
WHERE c.relkind = 'r' AND r.relrowsecurity
ORDER BY c.oid;

-- name: Assigned :one
-- Whether the transaction has an id: it has one only when it wrote a row or locked one.
SELECT (pg_current_xact_id_if_assigned() IS NOT NULL)::boolean AS assigned;

-- name: Written :one
-- The checked tables (leaves) the transaction wrote a row of, and whether it wrote a row of a bookkeeping table. The counts are
-- of attempts: a row written in a savepoint that was rolled back, or an update that changed nothing, counts.
SELECT
    ARRAY(
        SELECT c.leaf FROM unnest(sqlc.arg(checked)::bigint[]) AS c(leaf)
        WHERE pg_stat_get_xact_tuples_inserted(c.leaf::oid) + pg_stat_get_xact_tuples_updated(c.leaf::oid) + pg_stat_get_xact_tuples_deleted(c.leaf::oid) > 0
    )::bigint[] AS unrecorded,
    EXISTS (
        SELECT 1 FROM unnest(sqlc.arg(kept)::bigint[]) AS k(leaf)
        WHERE pg_stat_get_xact_tuples_inserted(k.leaf::oid) + pg_stat_get_xact_tuples_updated(k.leaf::oid) + pg_stat_get_xact_tuples_deleted(k.leaf::oid) > 0
    )::boolean AS kept_written;
