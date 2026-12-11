-- name: DumpTable :one
-- Every row of a table the transaction can see, as one JSON text in a fixed order. The wall suite runs it bound to an
-- Organization to learn what that Organization holds, and unbound to prove it holds nothing. The table is a name found in the
-- catalogue, quoted by format(%I), so the statement is one fixed text and the name can only be an identifier.
SELECT query_to_xml(
    format('SELECT coalesce(jsonb_agg(to_jsonb(t) ORDER BY t::text), ''[]''::jsonb)::text AS dump FROM %I.%I AS t', @schema_name::text, @table_name::text),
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
