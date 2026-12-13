-- name: MonthsEnd :many
-- For each of the named tables of the kernel's schema, where its months end: the upper bound of its last partition, the first moment
-- no partition takes a row. The catalogue writes a bound as text (FOR VALUES FROM (...) TO ('...')); the text after TO is read back as
-- a time in the same session, so the session's style of dates does not matter. A table with no partition ends at the epoch, and an
-- open last bound (MAXVALUE) at the year 9999. It reads the catalogue only, never a row of an Organization.
SELECT
    p.relname::text AS table_name,
    coalesce(max(
        CASE
            WHEN btrim(split_part(pg_get_expr(c.relpartbound, c.oid), ') TO (', 2), ''')') = 'MAXVALUE' THEN '9999-12-31 00:00:00+00'::timestamptz
            ELSE nullif(btrim(split_part(pg_get_expr(c.relpartbound, c.oid), ') TO (', 2), ''')'), '')::timestamptz
        END
    ), '1970-01-01 00:00:00+00'::timestamptz)::timestamptz AS months_end
FROM pg_catalog.pg_class p
JOIN pg_catalog.pg_namespace n ON n.oid = p.relnamespace
LEFT JOIN pg_catalog.pg_inherits i ON i.inhparent = p.oid
LEFT JOIN pg_catalog.pg_class c ON c.oid = i.inhrelid
WHERE n.nspname = 'kernel' AND p.relname = ANY(@table_names::text[])
GROUP BY p.relname
ORDER BY p.relname;

-- name: ValidIndexes :many
-- Of the named indexes of the kernel's schema, those that exist and are valid: an index of a partitioned table is valid once
-- every partition has its own copy, attached. It reads the catalogue only, never a row of an Organization.
SELECT c.relname::text AS index_name
FROM pg_catalog.pg_class AS c
JOIN pg_catalog.pg_namespace AS n ON n.oid = c.relnamespace
JOIN pg_catalog.pg_index AS i ON i.indexrelid = c.oid
WHERE n.nspname = 'kernel' AND c.relname = ANY (@names::text[]) AND i.indisvalid
ORDER BY c.relname;
