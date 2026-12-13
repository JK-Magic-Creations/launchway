-- name: ListTables :many
-- Every table the migrations made (partitions included: a partition is a table that is read and written on its own),
-- except the system's.
SELECT c.oid::bigint AS oid, n.nspname::text AS schema_name, c.relname::text AS table_name,
       c.relrowsecurity AS row_security, c.relforcerowsecurity AS row_security_forced,
       c.relispartition AS is_partition, (c.relkind = 'p')::boolean AS is_partitioned,
       c.relpersistence::text AS persistence,
       coalesce((SELECT h.inhparent FROM pg_catalog.pg_inherits h WHERE h.inhrelid = c.oid), 0)::bigint AS parent_oid
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 2, 3;

-- name: ListRelations :many
-- Every relation of any kind outside the system's schemas, so a kind the check does not handle is found, not skipped.
SELECT n.nspname::text AS schema_name, c.relname::text AS relation_name, c.relkind::text AS kind
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListObjects :many
-- Objects that a migration may not make, of any kind other than relations: schemas, functions, triggers, types,
-- extensions.
SELECT 'schema'::text AS kind, n.nspname::text AS schema_name, ''::text AS object_name
FROM pg_catalog.pg_namespace n
WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
UNION ALL
SELECT 'function', n.nspname::text, p.proname::text
FROM pg_catalog.pg_proc p
JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
UNION ALL
SELECT 'trigger', n.nspname::text, g.tgname::text
FROM pg_catalog.pg_trigger g
JOIN pg_catalog.pg_class c ON c.oid = g.tgrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE NOT g.tgisinternal
UNION ALL
SELECT 'type', n.nspname::text, t.typname::text
FROM pg_catalog.pg_type t
JOIN pg_catalog.pg_namespace n ON n.oid = t.typnamespace
WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
  AND t.typtype IN ('e', 'd', 'r', 'm')
UNION ALL
SELECT 'extension', ''::text, e.extname::text
FROM pg_catalog.pg_extension e
WHERE e.extname <> 'plpgsql'
ORDER BY 1, 2, 3;

-- name: ListColumns :many
-- The columns of every table, with the type they come to once a domain is replaced by what it is made of and an
-- array by what it holds, so a rule about a type cannot be dodged by wrapping it.
SELECT a.attrelid::bigint AS table_oid, a.attnum::int AS position, a.attname::text AS column_name,
       format_type(a.atttypid, a.atttypmod)::text AS data_type,
       format_type(et.oid, NULL)::text AS base_type,
       t.typtype::text AS type_kind,
       a.attnotnull AS not_null
FROM pg_catalog.pg_attribute a
JOIN pg_catalog.pg_type t ON t.oid = a.atttypid
JOIN pg_catalog.pg_type bt ON bt.oid = CASE WHEN t.typtype = 'd' THEN t.typbasetype ELSE t.oid END
JOIN pg_catalog.pg_type et ON et.oid = CASE WHEN bt.typcategory = 'A' THEN bt.typelem ELSE bt.oid END
JOIN pg_catalog.pg_class c ON c.oid = a.attrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND a.attnum > 0 AND NOT a.attisdropped
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListConstraints :many
SELECT k.conrelid::bigint AS table_oid, k.conname::text AS constraint_name, k.contype::text AS kind,
       k.convalidated AS is_validated, k.confrelid::bigint AS referenced_table_oid,
       (k.conparentid <> 0 OR NOT k.conislocal)::boolean AS is_inherited,
       k.conkey::int2[] AS columns, k.confkey::int2[] AS referenced_columns,
       pg_get_constraintdef(k.oid)::text AS definition
FROM pg_catalog.pg_constraint k
JOIN pg_catalog.pg_class c ON c.oid = k.conrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListIndexes :many
SELECT i.indrelid::bigint AS table_oid, ic.relname::text AS index_name, i.indisunique AS is_unique,
       i.indisprimary AS is_primary, i.indisvalid AS is_valid,
       i.indkey::text AS key_columns,
       EXISTS (SELECT 1 FROM pg_catalog.pg_inherits h WHERE h.inhrelid = i.indexrelid)::boolean AS is_inherited,
       EXISTS (SELECT 1 FROM pg_catalog.pg_constraint k WHERE k.conindid = i.indexrelid AND k.contype IN ('p', 'u', 'x'))::boolean AS backs_constraint
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid
JOIN pg_catalog.pg_class c ON c.oid = i.indrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE c.relkind IN ('r', 'p')
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2;

-- name: ListPolicies :many
-- Every policy with what it applies to, so the set of a table can be compared with the one canonical policy exactly.
SELECT p.polrelid::bigint AS table_oid, p.polname::text AS policy_name, p.polcmd::text AS command,
       p.polpermissive AS is_permissive, (p.polroles = '{0}'::oid[])::boolean AS is_for_everyone,
       coalesce(pg_get_expr(p.polqual, p.polrelid), '')::text AS using_expression,
       coalesce(pg_get_expr(p.polwithcheck, p.polrelid), '')::text AS check_expression
FROM pg_catalog.pg_policy p
ORDER BY 1, 2;

-- name: ListComments :many
-- Every comment on a table or a column of the tables the migrations made: what the database holds of the classification.
SELECT n.nspname::text AS schema_name, c.relname::text AS table_name, COALESCE(a.attname, '')::text AS column_name, d.description::text AS comment
FROM pg_catalog.pg_description d
JOIN pg_catalog.pg_class c ON c.oid = d.objoid AND d.classoid = 'pg_catalog.pg_class'::regclass
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
LEFT JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid AND a.attnum = d.objsubid AND d.objsubid > 0
WHERE c.relkind IN ('r', 'p') AND NOT c.relispartition
  AND n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
ORDER BY 1, 2, 3;

-- name: ListMarks :many
-- Every trigger that runs the function of the mark of a write (kernel.unit_written) or carries the name of one, with what it is
-- (its type bits, its transition tables, its arguments, its function) and whether it fires, so the set of a table can be compared
-- with the four kernel.wall makes exactly.
SELECT g.tgrelid::bigint AS table_oid, g.tgname::text AS trigger_name, g.tgtype::integer AS type_bits,
       coalesce(g.tgoldtable::text, '')::text AS old_table, coalesce(g.tgnewtable::text, '')::text AS new_table,
       g.tgargs AS arguments, (n.nspname || '.' || p.proname)::text AS function_name, (g.tgenabled = 'O')::boolean AS fires
FROM pg_catalog.pg_trigger g
JOIN pg_catalog.pg_proc p ON p.oid = g.tgfoid
JOIN pg_catalog.pg_namespace n ON n.oid = p.pronamespace
WHERE NOT g.tgisinternal
  AND ((n.nspname = 'kernel' AND p.proname = 'unit_written') OR g.tgname LIKE 'unit\_written\_%')
ORDER BY 1, 2;
