-- name: A :exec
UPDATE notes.items SET done = true WHERE org_id = @org_id;

-- name: B :many
WITH mine AS (SELECT id FROM notes.items WHERE org_id = @org_id) SELECT id FROM mine;
