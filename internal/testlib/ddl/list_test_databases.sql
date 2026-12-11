SELECT d.datname::text AS name, coalesce(shobj_description(d.oid, 'pg_database'), '')::text AS note
FROM pg_catalog.pg_database d
WHERE d.datname LIKE 'lw\_test\_%' OR d.datname LIKE 'lw\_tpl\_%'
ORDER BY 1
