-- name: A :many
SELECT id, row_number() OVER (ORDER BY id) FROM t WHERE a ~~ 'x%' ORDER BY id FOR UPDATE SKIP LOCKED;
