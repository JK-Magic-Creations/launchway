-- name: A :one
SELECT 1;

-- name: B :exec
INSERT INTO t (a) VALUES (1);

-- name: C :exec
UPDATE t SET a = 2;

-- name: D :exec
DELETE FROM t;

-- name: E :many
WITH x AS (SELECT 1 AS n) SELECT n FROM x;
