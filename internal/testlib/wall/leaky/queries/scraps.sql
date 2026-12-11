-- name: AddScrap :one
INSERT INTO leaky.scraps (org_id, id, body)
VALUES (@org_id, @id, @body)
RETURNING *;

-- name: ListScraps :many
-- The leak: it forgets the Organization, and nothing else holds it back.
SELECT * FROM leaky.scraps ORDER BY id;

-- name: RewriteScrap :one
-- The leak that writes: it finds the row by its id alone.
UPDATE leaky.scraps SET body = @body WHERE id = @id
RETURNING *;
