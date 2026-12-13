-- name: A :one
SELECT kernel.bind_for_write('launchway.unit_recorded', @id::uuid)::text;
