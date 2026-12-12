-- name: ListTables :many
-- Every ordinary or partitioned table outside the system schemas, except a partition (the sweep and the wall suite work on
-- the table a partition belongs to), with what the tenancy part needs to know: whether it has the scope column, whether it
-- has an id, whether row-level security is enabled and forced, and whether the asking login may delete from it.
SELECT
    n.nspname::text AS schema_name,
    c.relname::text AS table_name,
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_attribute a
        WHERE a.attrelid = c.oid AND a.attname = @scope_column::text AND a.attnum > 0 AND NOT a.attisdropped
    )::boolean AS has_scope,
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_attribute a
        WHERE a.attrelid = c.oid AND a.attname = 'id' AND a.attnum > 0 AND NOT a.attisdropped
    )::boolean AS has_id,
    (c.relrowsecurity AND c.relforcerowsecurity)::boolean AS is_walled,
    -- Whether the login that asks may delete from the table. The tables that only ever grow (the ledger of the Organizations)
    -- are held by the migration runner so that it may not, and the sweep leaves them to the work that is allowed to.
    has_table_privilege(current_user, c.oid, 'DELETE')::boolean AS can_delete
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND NOT c.relispartition
  AND n.nspname NOT LIKE 'pg\_%'
  AND n.nspname <> 'information_schema'
ORDER BY n.nspname, c.relname;
