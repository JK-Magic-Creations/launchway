-- name: InsertEntry :one
-- One entry of the Organization. It holds the place of a value and never the value.
INSERT INTO vault.entries (org_id, id, name, use, store_kind, store_name, key, field, description, created_by_kind, created_by, created_at, updated_at)
VALUES (@org_id, @id, @name, @use, @store_kind, @store_name, @key, @field, @description, @created_by_kind, @created_by, @now::timestamptz, @now::timestamptz)
RETURNING *;

-- name: GetEntryByName :one
-- The entry of the Organization with the name; no row when there is none.
SELECT * FROM vault.entries WHERE org_id = @org_id AND name = @name::text;

-- name: ListEntries :many
-- A page of the entries of the Organization in the order of their ids, after the id given (the nil id for the first page).
SELECT * FROM vault.entries WHERE org_id = @org_id AND id > @after ORDER BY id LIMIT @page_size::int;

-- name: CountEntries :one
SELECT count(*) FROM vault.entries WHERE org_id = @org_id;

-- name: UpdateEntry :one
-- Changes what an entry says about where its value is kept and what it is for; no row when there is none.
UPDATE vault.entries
SET use = @use, store_kind = @store_kind, store_name = @store_name, key = @key, field = @field, description = @description, updated_at = @now::timestamptz
WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: DeleteEntry :one
-- Takes an entry away, and answers it; no row when there is none.
DELETE FROM vault.entries WHERE org_id = @org_id AND id = @id RETURNING *;

-- name: EraseEntries :execrows
-- A batch of an Organization's entries, for its deletion.
DELETE FROM vault.entries
WHERE vault.entries.org_id = @org_id::uuid AND vault.entries.id IN (
    SELECT e.id FROM vault.entries e WHERE e.org_id = @org_id::uuid ORDER BY e.id LIMIT @batch::int
);
