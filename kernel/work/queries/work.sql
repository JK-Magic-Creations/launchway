-- The statements of the end of a unit of work (kernel/work). None reads or writes a row of any table: three read the catalogue
-- once when the server starts, and the end of a unit reads the transaction's own mark of what it wrote.

-- name: WalledRoots :many
-- Every table behind the wall that is not a partition of another: the tables a declaration of bookkeeping may name.
SELECT (n.nspname || '.' || c.relname)::text AS name
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND c.relrowsecurity AND NOT c.relispartition
ORDER BY 1;

-- name: WallState :many
-- Every table behind the wall, and every partition of one: its name, the name of its root, whether it holds rows, whether it is
-- walled itself (row-level security enabled and forced), and each trigger of the mark or of the check at commit it has (by name,
-- or by the function it runs), as "<enabled> <definition>" with the definition as the database prints it, sorted by name. The
-- kernel does not start unless each table has exactly the triggers kernel.wall makes, firing (data.WallTriggers).
SELECT (n.nspname || '.' || c.relname)::text AS name, (rn.nspname || '.' || r.relname)::text AS root, (c.relkind = 'r')::boolean AS leaf,
       (c.relrowsecurity AND c.relforcerowsecurity)::boolean AS walled,
       coalesce((
           SELECT array_agg(g.tgenabled::text || ' ' || pg_catalog.pg_get_triggerdef(g.oid) ORDER BY g.tgname)
           FROM pg_catalog.pg_trigger g
           JOIN pg_catalog.pg_proc p ON p.oid = g.tgfoid
           JOIN pg_catalog.pg_namespace pn ON pn.oid = p.pronamespace
           WHERE g.tgrelid = c.oid AND NOT g.tgisinternal
             AND (g.tgname LIKE 'unit\_written\_%' OR g.tgname = 'unit_commit' OR (pn.nspname = 'kernel' AND p.proname IN ('unit_written', 'unit_commit')))
       ), '{}')::text[] AS triggers
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_class r ON r.oid = coalesce(pg_catalog.pg_partition_root(c.oid), c.oid)
JOIN pg_catalog.pg_namespace rn ON rn.oid = r.relnamespace
WHERE c.relkind IN ('r', 'p') AND (c.relrowsecurity OR r.relrowsecurity)
ORDER BY 1;

-- name: UnitFunctions :many
-- The functions of the mark and of the check at commit, and the ledger's trigger of the record, as the database holds them: the
-- body and whether it runs with its owner's rights, for each function; the definition and whether it fires, for the trigger.
SELECT p.proname::text AS name, p.prosrc::text AS body, p.prosecdef AS definer
FROM pg_catalog.pg_proc p
JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname = 'kernel' AND p.proname IN ('unit_written', 'unit_recorded', 'unit_commit')
ORDER BY 1;

-- name: RecordMarks :many
-- Every trigger that runs the function of the record's mark, or carries its name, as "<enabled> <definition>".
SELECT (g.tgenabled::text || ' ' || pg_catalog.pg_get_triggerdef(g.oid))::text AS trigger
FROM pg_catalog.pg_trigger g
JOIN pg_catalog.pg_proc p ON p.oid = g.tgfoid
JOIN pg_catalog.pg_namespace pn ON pn.oid = p.pronamespace
WHERE NOT g.tgisinternal AND (g.tgname = 'unit_recorded' OR (pn.nspname = 'kernel' AND p.proname = 'unit_recorded'))
ORDER BY 1;

-- name: Written :one
-- The tables behind the wall the transaction wrote a row of (or truncated), by the names of their roots, joined by commas: the
-- mark the triggers of kernel.wall leave, empty when the transaction wrote none.
SELECT coalesce(current_setting('launchway.unit_written', true), '')::text AS written;
