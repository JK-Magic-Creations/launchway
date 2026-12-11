-- name: A :one
SELECT DISTINCT ON (pg_sleep(1)) 1;
