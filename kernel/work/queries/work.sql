-- The statements of the end of a unit of work (kernel/work). The only rows of a table any of them reads are those of the ledger of migrations, once when
-- the server starts: the rest read the catalogue once when the server starts, and the end of a unit reads the transaction's own
-- mark of what it wrote.

-- name: WalledRoots :many
-- Every table behind the wall that is not a partition of another: the tables a declaration of bookkeeping may name.
SELECT (n.nspname || '.' || c.relname)::text AS name
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND c.relrowsecurity AND NOT c.relispartition
ORDER BY 1;

-- name: KernelMigrations :many
-- The versions of the kernel's own migrations (the source data.KernelName) that the ledger records as applied: which of the build's
-- the database has, and so which triggers and functions of the kernel's it is to have.
SELECT version
FROM kernel.schema_migrations
WHERE source = 'kernel'
ORDER BY version;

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
-- The functions of the mark and of the check at commit as the database holds them, every function of those names in the kernel's
-- schema: the body, the language, how many arguments it takes and its result, the settings it runs with (its search path), whether it runs with
-- its owner's rights, and whether its owner is the owner of the kernel's schema.
SELECT p.proname::text AS name, p.prosrc::text AS body, l.lanname::text AS language,
       p.pronargs::integer AS arguments, pg_catalog.format_type(p.prorettype, NULL)::text AS result,
       coalesce(p.proconfig::text, '')::text AS config, p.prosecdef AS definer, (p.proowner = n.nspowner)::boolean AS owned
FROM pg_catalog.pg_proc p
JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
JOIN pg_catalog.pg_language l ON l.oid = p.prolang
WHERE n.nspname = 'kernel' AND p.proname IN ('unit_written', 'unit_recorded', 'unit_commit')
ORDER BY 1, 4;

-- name: OtherTriggers :many
-- Every trigger of every table outside the server's own schemas that is not a mark or a check of the wall on a table behind it
-- (WallState compares those), nor a copy the
-- database keeps on a partition of a trigger of its partitioned table, as "<enabled> <definition>": the kernel's own triggers,
-- and nothing else.
SELECT (g.tgenabled::text || ' ' || pg_catalog.pg_get_triggerdef(g.oid))::text AS trigger
FROM pg_catalog.pg_trigger g
JOIN pg_catalog.pg_class c ON c.oid = g.tgrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_class r ON r.oid = coalesce(pg_catalog.pg_partition_root(c.oid), c.oid)
JOIN pg_catalog.pg_proc p ON p.oid = g.tgfoid
JOIN pg_catalog.pg_namespace pn ON pn.oid = p.pronamespace
WHERE NOT g.tgisinternal AND g.tgparentid = 0 AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%'
  AND NOT ((c.relrowsecurity OR r.relrowsecurity)
           AND (g.tgname LIKE 'unit\_written\_%' OR g.tgname = 'unit_commit' OR (pn.nspname = 'kernel' AND p.proname IN ('unit_written', 'unit_commit'))))
ORDER BY 1;

-- name: OffTriggers :one
-- How many triggers of the tables outside the server's own schemas do not fire as the kernel made them, copies on partitions too.
SELECT pg_catalog.count(*)::bigint AS off
FROM pg_catalog.pg_trigger g
JOIN pg_catalog.pg_class c ON c.oid = g.tgrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE NOT g.tgisinternal AND g.tgenabled <> 'O' AND n.nspname NOT IN ('pg_catalog', 'information_schema') AND n.nspname NOT LIKE 'pg\_%';

-- name: Policies :many
-- Every policy of every table, as "<table> <name> <permissive> <command> <roles> <using> <with check>", the expressions as the
-- database prints them.
SELECT (n.nspname || '.' || c.relname || ' ' || pol.polname || ' ' || pol.polpermissive::text || ' ' || pol.polcmd::text || ' ' ||
        pol.polroles::text || ' ' || coalesce(pg_catalog.pg_get_expr(pol.polqual, pol.polrelid), '') || ' ' ||
        coalesce(pg_catalog.pg_get_expr(pol.polwithcheck, pol.polrelid), ''))::text AS policy
FROM pg_catalog.pg_policy pol
JOIN pg_catalog.pg_class c ON c.oid = pol.polrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
ORDER BY 1;

-- name: Written :one
-- The tables behind the wall the transaction wrote a row of (or truncated), by the names of their roots, joined by commas: the
-- mark the triggers of kernel.wall leave, empty when the transaction wrote none.
SELECT coalesce(current_setting('launchway.unit_written', true), '')::text AS written;
