-- name: A :one
SELECT (SELECT set_config('x', 'y', false));
