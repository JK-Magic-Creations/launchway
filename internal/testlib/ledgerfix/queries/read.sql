-- name: EntryFacts :many
-- The facts of the entries of one topic in the bound Organization's ledger, as text, in the order they happened.
SELECT facts::text AS facts FROM kernel.record_entries WHERE topic = @topic::text ORDER BY happened_at, id;

-- name: TablesHoldingText :many
-- The tables of the database, as schema.table, that hold the text in some row, seen as the bound Organization (a table behind the
-- wall shows that Organization's rows only): a search of the whole database for a value that must be in none of it.
SELECT (t.table_schema || '.' || t.table_name)::text AS table_name
FROM information_schema.tables t
WHERE t.table_type = 'BASE TABLE' AND t.table_schema NOT IN ('pg_catalog', 'information_schema')
  AND (xpath('/row/n/text()', query_to_xml(format('SELECT count(*) AS n FROM %I.%I x WHERE x::text LIKE %L', t.table_schema, t.table_name, '%' || @needle::text || '%'), false, true, '')))[1]::text::bigint > 0
ORDER BY 1;
