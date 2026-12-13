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

-- name: CountRead :exec
-- One more read of a note: the first makes the row.
INSERT INTO example.reads (org_id, id)
VALUES (@org_id, @id)
ON CONFLICT (org_id, id) DO UPDATE SET reads = example.reads.reads + 1;

-- name: ReadsOf :one
SELECT reads FROM example.reads WHERE org_id = @org_id AND id = @id;

-- name: EraseNotes :execrows
-- A batch of an Organization's notes, for its deletion.
DELETE FROM example.notes
WHERE example.notes.org_id = @org_id::uuid AND example.notes.id IN (
    SELECT n.id FROM example.notes n WHERE n.org_id = @org_id::uuid ORDER BY n.id LIMIT @batch::int
);

-- name: EraseReads :execrows
-- A batch of an Organization's counts of reads, for its deletion.
DELETE FROM example.reads
WHERE example.reads.org_id = @org_id::uuid AND example.reads.id IN (
    SELECT r.id FROM example.reads r WHERE r.org_id = @org_id::uuid ORDER BY r.id LIMIT @batch::int
);

-- name: RenameNote :execrows
UPDATE example.notes SET body = @body WHERE org_id = @org_id AND id = @id;

-- name: DeleteNote :execrows
-- Its tags go with it: the foreign key cascades.
DELETE FROM example.notes WHERE org_id = @org_id AND id = @id;

-- name: AddTag :one
-- A tag of a note of the Organization: no row when there is no such note.
INSERT INTO example.tags (org_id, id, note_id, tag)
SELECT n.org_id, @id, n.id, @tag FROM example.notes n WHERE n.org_id = @org_id AND n.id = @note_id
RETURNING *;

-- name: TagsOf :many
SELECT * FROM example.tags WHERE org_id = @org_id AND note_id = @note_id ORDER BY id;
