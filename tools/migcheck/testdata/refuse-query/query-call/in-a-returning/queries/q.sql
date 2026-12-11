-- name: A :one
UPDATE t SET a = 1 RETURNING pg_sleep(1);
