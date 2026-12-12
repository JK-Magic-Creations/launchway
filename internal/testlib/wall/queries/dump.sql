-- name: DumpTable :one
-- Every row of a table the transaction can see, as one JSON text in a fixed order. The wall suite runs it bound to an
-- Organization to learn what that Organization holds, and unbound to prove it holds nothing. The table is a name found in the
-- catalogue, quoted by format(%I), so the statement is one fixed text and the name can only be an identifier.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t::text), ''[]''::jsonb)::text AS dump FROM %I.%I AS t', @schema_name::text, @table_name::text),
    false, true, '')::text AS document;

-- name: DumpPage :one
-- The rows of a table that are stored in blocks from one number up to another, as one JSON text: the scan of what the tests left in a
-- database reads a table with a million rows a range of blocks at a time, since one JSON text of them all would be larger than the
-- database allows. A range of blocks is read by the identifier of the rows, with no sort. With a list of columns only those are read,
-- and with none, all of them. With the suspect flag only the rows that break the shape of a sealed column (fewer bytes than the shortest
-- envelope, or a first byte other than 1) or hold an empty wrapped one are read: the rest cannot be judged wrong.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(p)), ''[]''::jsonb)::text AS dump FROM (SELECT %s FROM %I.%I AS t WHERE t.ctid >= ''(%s,0)''::tid AND t.ctid < ''(%s,0)''::tid AND (%s)) AS p', coalesce((SELECT string_agg(format('%I', c), ', ') FROM unnest(@columns::text[]) AS c), '*'), @schema_name::text, @table_name::text, @from_block::int8, @to_block::int8,
        CASE WHEN @suspect::bool THEN coalesce((SELECT string_agg(cond, ' OR ') FROM (
            SELECT format('(to_jsonb(t) ->> %L IS NOT NULL AND (length(to_jsonb(t) ->> %L) < 126 OR substr(to_jsonb(t) ->> %L, 3, 2) <> ''01''))', c, c, c) AS cond FROM unnest(@sealed_columns::text[]) AS c
            UNION ALL
            SELECT format('(to_jsonb(t) ->> %L = ''\x'')', c) AS cond FROM unnest(@wrapped_columns::text[]) AS c) AS conds), 'false') ELSE 'true' END),
    false, true, '')::text AS document;

-- name: RelationBlocks :one
-- How many blocks a table has now, as the XML of one row with one count.
SELECT query_to_xml(
    format('SELECT (pg_relation_size(''%I.%I''::regclass) / current_setting(''block_size'')::int8)::text AS blocks', @schema_name::text, @table_name::text),
    false, true, '')::text AS document;

-- name: LockWaiters :one
-- The sessions of this database waiting for a lock right now, as the XML of one row with one count: what a test looks at to know
-- that a statement is held up by another transaction, instead of guessing from a pause. Read like the dump, through the XML.
SELECT query_to_xml(
    'SELECT count(*) AS waiting FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = ''Lock''',
    false, true, '')::text AS document;

-- name: IdleInTransaction :one
-- The sessions of this database that sit idle inside an open transaction right now, as the XML of one row with one count: what a
-- test looks at to know that the pool has ended a transaction its holder left idle.
SELECT query_to_xml(
    'SELECT count(*) AS idle FROM pg_stat_activity WHERE datname = current_database() AND state = ''idle in transaction''',
    false, true, '')::text AS document;

-- name: RowVersions :one
-- The version stamp of every row of a table, as one XML text in a fixed order: the stamp changes whenever a statement writes the row,
-- whether or not its values change, so a test can tell a row that was read from one that was written.
SELECT query_to_xml(
    format('SELECT t.ctid::text AS place, t.xmin::text AS version FROM %I.%I AS t ORDER BY 1', @schema_name::text, @table_name::text),
    false, true, '')::text AS document;

-- name: BindOrganization :exec
-- Binds the transaction to an Organization the way the tenancy part does, on a handle that is not the tenancy part's: the wall
-- suite uses it to look at the tables as the owner login, which the data layer will not open a pool for.
SELECT set_config('launchway.org', @org::text, true);

-- name: ProtectedTables :one
-- Every ordinary table of the database outside the system schemas, with each of its columns, the type of the column and the comment on it (the classification), as one JSON
-- text in a fixed order, read through the XML like the dump. A scan of what the tests left in the database looks at every column, and
-- must know which ones are sealed.
SELECT query_to_xml(
    'SELECT coalesce(jsonb_agg(jsonb_build_object(''schema'', n.nspname, ''table'', c.relname, ''column'', a.attname, ''type'', format_type(a.atttypid, a.atttypmod), ''comment'', coalesce(col_description(c.oid, a.attnum), '''')) ORDER BY n.nspname, c.relname, a.attnum), ''[]''::jsonb)::text AS columns FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid WHERE c.relkind IN (''r'', ''p'') AND a.attnum > 0 AND NOT a.attisdropped AND n.nspname NOT IN (''pg_catalog'', ''information_schema'') AND n.nspname NOT LIKE ''pg_toast%''',
    false, true, '')::text AS document;
