-- name: ListTables :many
-- Every table the migrations made, except the system's and the partitions of another table.
SELECT c.oid::bigint AS oid, n.nspname::text AS schema_name, c.relname::text AS table_name,
       c.relrowsecurity AS row_security, c.relforcerowsecurity AS row_security_forced
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND NOT c.relispartition
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 2, 3;

-- name: ListColumns :many
SELECT a.attrelid::bigint AS table_oid, a.attnum::int AS position, a.attname::text AS column_name,
       format_type(a.atttypid, a.atttypmod)::text AS data_type, t.typtype::text AS type_kind,
       a.attnotnull AS not_null
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_type t ON t.oid = a.atttypid
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND a.attnum > 0 AND NOT a.attisdropped
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListConstraints :many
SELECT k.conrelid::bigint AS table_oid, k.conname::text AS constraint_name, k.contype::text AS kind,
       k.convalidated AS is_validated, k.confrelid::bigint AS referenced_table_oid,
       k.conkey::int2[] AS columns, k.confkey::int2[] AS referenced_columns,
       pg_get_constraintdef(k.oid)::text AS definition
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid = k.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListIndexes :many
SELECT i.indrelid::bigint AS table_oid, ic.relname::text AS index_name, i.indisunique AS is_unique,
       i.indisprimary AS is_primary, i.indisvalid AS is_valid,
       i.indkey::text AS key_columns,
       EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conindid = i.indexrelid AND k.contype IN ('p', 'u', 'x'))::boolean AS backs_constraint
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid
JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListPolicies :many
SELECT p.polrelid::bigint AS table_oid, p.polname::text AS policy_name,
       coalesce(pg_get_expr(p.polqual, p.polrelid), '')::text AS using_expression,
       coalesce(pg_get_expr(p.polwithcheck, p.polrelid), '')::text AS check_expression
FROM pg_catalog.pg_policy p
ORDER BY 1, 2;
