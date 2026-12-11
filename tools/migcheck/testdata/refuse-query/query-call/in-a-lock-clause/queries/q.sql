-- name: A :one
SELECT id FROM t WHERE id = (SELECT 1 FROM pg_sleep(1)) FOR UPDATE;
