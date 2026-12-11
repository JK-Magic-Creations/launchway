-- name: A :one
WITH c AS (SELECT set_config('x', 'y', false)) SELECT * FROM c;
