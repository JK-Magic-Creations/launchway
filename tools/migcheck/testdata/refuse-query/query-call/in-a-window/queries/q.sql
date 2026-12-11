-- name: A :one
SELECT row_number() OVER (ORDER BY pg_sleep(1));
