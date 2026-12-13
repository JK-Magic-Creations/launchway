-- name: A :one
SELECT current_setting('launchway.' || @name::text, true)::text;
