-- name: A :one
SELECT has_table_privilege('x', 'y', 'SELECT') FROM pg_catalog.pg_class LIMIT 1;
