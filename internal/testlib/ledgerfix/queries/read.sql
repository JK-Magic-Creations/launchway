-- name: EntryFacts :many
-- The facts of the entries of one topic in the bound Organization's ledger, as text, in the order they happened.
SELECT facts::text AS facts FROM kernel.record_entries WHERE topic = @topic::text ORDER BY happened_at, id;

-- name: BaseTables :many
-- The tables of the database, as schema.table, that the login can read.
SELECT (t.table_schema || '.' || t.table_name)::text AS table_name
FROM information_schema.tables t
WHERE t.table_type = 'BASE TABLE' AND t.table_schema NOT IN ('pg_catalog', 'information_schema')
ORDER BY 1;

-- name: TableText :one
-- Every row of a table the transaction can see, as one text. The table is a name found in the catalogue, quoted by format(%I), so
-- the statement is one fixed text and the name can only be an identifier.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t::text), ''[]''::jsonb)::text AS dump FROM %I.%I AS t', @schema_name::text, @table_name::text),
    false, true, '')::text AS document;
