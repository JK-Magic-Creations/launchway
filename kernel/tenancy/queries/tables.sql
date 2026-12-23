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

-- name: ListForeignKeys :many
-- Every foreign key outside the system schemas, between the tables as ListTables names them (the copies a partitioned table gives its
-- partitions are left out). The sweep orders its deletions by them: the rows that refer go before the rows referred to.
SELECT
    cn.nspname::text AS child_schema,
    c.relname::text AS child_table,
    pn.nspname::text AS parent_schema,
    p.relname::text AS parent_table,
    k.conname::text AS name,
    k.confdeltype::text AS on_delete,
    -- Checked at the end of its transaction unless the transaction asks otherwise.
    k.condeferred::boolean AS is_deferred,
    -- The key pairs the Organization column of the one table with that of the other, so a row can only refer to a row of its own.
    EXISTS (SELECT 1 FROM unnest(k.conkey) WITH ORDINALITY AS c(attnum, n)
        JOIN unnest(k.confkey) WITH ORDINALITY AS p(attnum, n) ON p.n = c.n
        JOIN pg_catalog.pg_attribute ca ON ca.attrelid = k.conrelid AND ca.attnum = c.attnum AND ca.attname = 'org_id'
        JOIN pg_catalog.pg_attribute pa ON pa.attrelid = k.confrelid AND pa.attnum = p.attnum AND pa.attname = 'org_id')::boolean AS is_paired
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid = k.conrelid
JOIN pg_catalog.pg_namespace cn ON cn.oid = c.relnamespace
JOIN pg_catalog.pg_class p ON p.oid = k.confrelid
JOIN pg_catalog.pg_namespace pn ON pn.oid = p.relnamespace
WHERE k.contype = 'f' AND k.conparentid = 0
ORDER BY cn.nspname, c.relname, k.conname;
