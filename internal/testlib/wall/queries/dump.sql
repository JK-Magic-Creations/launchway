-- name: DumpTable :one
-- Every row of a table the transaction can see, as one JSON text in a fixed order. The wall suite runs it bound to an
-- Organization to learn what that Organization holds, and unbound to prove it holds nothing. The table is a name found in the
-- catalogue, quoted by format(%I), so the statement is one fixed text and the name can only be an identifier.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t::text), ''[]''::jsonb)::text AS dump FROM %I.%I AS t', @schema_name::text, @table_name::text),
    false, true, '')::text AS document;

-- name: DumpPage :one
-- The rows of a table that are stored in blocks from one number up to another, as one JSON text: the scan of what the tests left in a
-- database looks for a test's marker in every column of a table a range of blocks at a time, since one JSON text of a large table would
-- be larger than the database allows. A range of blocks is read by the identifier of the rows, with no sort.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(t)), ''[]''::jsonb)::text AS dump FROM %I.%I AS t WHERE t.ctid >= ''(%s,0)''::tid AND t.ctid < ''(%s,0)''::tid', @schema_name::text, @table_name::text, @from_block::int8, @to_block::int8),
    false, true, '')::text AS document;

-- name: ShapeFaults :one
-- How many rows of a table break the shape of each of the protected columns given, as the XML of one row with one count for each
-- column, named f1, f2, ... in the order of the sealed columns, then the wrapped ones, then the others: for a sealed column, a value
-- that is shorter than the shortest envelope (62 bytes) or whose first byte is not the version (1); for a wrapped one, an empty value;
-- for a protected column of another type than bytea, any value. It is one aggregate over the table, judged in the database, so the
-- work is one statement whatever the size of the table and no value leaves the database.
SELECT query_to_xml(
    format('SELECT %s FROM %I.%I AS t', (
        SELECT string_agg(f, ', ' ORDER BY n) FROM (
            SELECT s.n, format('count(*) FILTER (WHERE t.%I IS NOT NULL AND NOT (octet_length(t.%I) >= 62 AND get_byte(t.%I, 0) = 1)) AS f%s', s.c, s.c, s.c, s.n) AS f
            FROM unnest(@sealed_columns::text[]) WITH ORDINALITY AS s(c, n)
            UNION ALL
            SELECT w.n + cardinality(@sealed_columns::text[]), format('count(*) FILTER (WHERE t.%I IS NOT NULL AND octet_length(t.%I) = 0) AS f%s', w.c, w.c, w.n + cardinality(@sealed_columns::text[]))
            FROM unnest(@wrapped_columns::text[]) WITH ORDINALITY AS w(c, n)
            UNION ALL
            SELECT o.n + cardinality(@sealed_columns::text[]) + cardinality(@wrapped_columns::text[]), format('count(t.%I) AS f%s', o.c, o.n + cardinality(@sealed_columns::text[]) + cardinality(@wrapped_columns::text[]))
            FROM unnest(@other_columns::text[]) WITH ORDINALITY AS o(c, n)) AS parts), @schema_name::text, @table_name::text),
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

-- name: LocksOfThisSession :one
-- What the session of the calling transaction holds, as the XML of the rows, one for each lock, for a test that asks what a unit of work
-- touched: a relation lock is taken by every statement that names a table (a read as much as a write) and is held to the end of the
-- transaction, so a table that is not in the answer was named by no statement; and every advisory lock. Only the relations of the schema
-- whose names begin with the prefix are listed. Read like the dump, through the XML.
SELECT query_to_xml(
    format('SELECT l.locktype::text AS locktype, COALESCE(c.relname, '''')::text AS relation FROM pg_locks l LEFT JOIN pg_class c ON c.oid = l.relation WHERE l.pid = pg_backend_pid() AND l.granted AND (l.locktype = ''advisory'' OR (l.locktype = ''relation'' AND c.relnamespace = %L::regnamespace AND c.relname LIKE %L)) ORDER BY 1, 2',
        @schema_name::text, @prefix::text || '%'),
    false, true, '')::text AS document;

-- name: StatementsThatWrote :one
-- How many statements of the calling transaction wrote the rows of a table that stand now, as the XML of one row with one count, for a test
-- that asks whether the work of a unit grows with its rows: every row a statement writes carries the number of that statement (cmin).
SELECT query_to_xml(
    format('SELECT count(DISTINCT cmin::text) AS statements FROM %I.%I WHERE xmin = pg_current_xact_id()::xid', @schema_name::text, @table_name::text),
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
-- Every ordinary and partitioned table of the database outside the system schemas (a partition is left out: a statement over its
-- parent reads it, and the parent carries the declarations), with each of its columns, the type of the column and the comment on it (the classification), as one JSON
-- text in a fixed order, read through the XML like the dump. A scan of what the tests left in the database looks at every column, and
-- must know which ones are sealed.
SELECT query_to_xml(
    'SELECT coalesce(jsonb_agg(jsonb_build_object(''schema'', n.nspname, ''table'', c.relname, ''column'', a.attname, ''type'', format_type(a.atttypid, a.atttypmod), ''comment'', coalesce(col_description(c.oid, a.attnum), '''')) ORDER BY n.nspname, c.relname, a.attnum), ''[]''::jsonb)::text AS columns FROM pg_catalog.pg_class c JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace JOIN pg_catalog.pg_attribute a ON a.attrelid = c.oid WHERE c.relkind IN (''r'', ''p'') AND NOT c.relispartition AND a.attnum > 0 AND NOT a.attisdropped AND n.nspname NOT IN (''pg_catalog'', ''information_schema'') AND n.nspname NOT LIKE ''pg_toast%''',
    false, true, '')::text AS document;
