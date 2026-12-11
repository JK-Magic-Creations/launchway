-- name: AddNote :one
INSERT INTO example.notes (org_id, id, body)
VALUES (@org_id, @id, @body)
RETURNING *;

-- name: GetNote :one
SELECT * FROM example.notes WHERE org_id = @org_id AND id = @id;

-- name: ListNotes :many
-- Keyset paging: the notes after the last one seen, oldest first (ids are time-ordered).
SELECT * FROM example.notes
WHERE org_id = @org_id AND id > @after_id::uuid
ORDER BY id
LIMIT @page_size::int;
