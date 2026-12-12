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

-- name: ListScrapsFor :many
-- The leak that takes the Organization as a parameter: on a table that is not walled the caller's value decides whose rows
-- come back.
SELECT * FROM leaky.scraps WHERE org_id = @org_id ORDER BY id;

-- name: CountScraps :one
-- The leak in a number: it counts every Organization's rows.
SELECT count(*) FROM leaky.scraps;

-- name: AddName :one
INSERT INTO leaky.names (org_id, id, name) VALUES (@org_id, @id, @name) RETURNING *;

-- name: AddHelperRow :one
INSERT INTO leaky.helper_rows (id, owner_tag, body) VALUES (@id, @owner_tag, @body) RETURNING *;

-- name: ListHelperRows :many
SELECT * FROM leaky.helper_rows ORDER BY id;

-- name: AddLooseRead :one
INSERT INTO leaky.loose_reads (org_id, id, body) VALUES (@org_id, @id, @body) RETURNING *;

-- name: AddLooseInsert :one
INSERT INTO leaky.loose_inserts (org_id, id, body) VALUES (@org_id, @id, @body) RETURNING *;

-- name: AddLooseUpdate :one
INSERT INTO leaky.loose_updates (org_id, id, body) VALUES (@org_id, @id, @body) RETURNING *;
