-- The statements of the end of a unit of work (kernel/work). None reads or writes a row of any table: two read the catalogue
-- once when the server starts, and the end of a unit reads the transaction's own mark of what it wrote.

-- name: WalledRoots :many
-- Every table behind the wall that is not a partition of another: the tables a declaration of bookkeeping may name.
SELECT (n.nspname || '.' || c.relname)::text AS name
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND c.relrowsecurity AND NOT c.relispartition
ORDER BY 1;

-- name: Unmarked :many
-- Every table behind the wall (a partition too) that lacks one of the four triggers of the mark of a write, or has one that does
-- not fire: the kernel does not start while one does, since a write to it would leave no mark.
SELECT (n.nspname || '.' || c.relname)::text AS name
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND c.relrowsecurity
  AND (
    SELECT count(*)
    FROM pg_catalog.pg_trigger g
    JOIN pg_catalog.pg_proc p ON p.oid = g.tgfoid
    JOIN pg_catalog.pg_namespace pn ON pn.oid = p.pronamespace
    WHERE g.tgrelid = c.oid AND g.tgenabled = 'O' AND pn.nspname = 'kernel' AND p.proname = 'unit_written'
      AND g.tgname IN ('unit_written_insert', 'unit_written_update', 'unit_written_delete', 'unit_written_truncate')
  ) <> 4
ORDER BY 1;

-- name: Written :one
-- The tables behind the wall the transaction wrote a row of (or truncated), by the names of their roots, joined by commas: the
-- mark the triggers of kernel.wall leave, empty when the transaction wrote none.
SELECT coalesce(current_setting('launchway.unit_written', true), '')::text AS written;
