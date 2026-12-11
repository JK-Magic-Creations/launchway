-- The sanctioned shapes for the queries a list screen needs. docs/data.md shows each one, and the tests of this package
-- run each one, so the documentation cannot drift from what works.

-- name: SearchWidgets :many
-- Optional filters: a parameter written sqlc.narg is nullable, and a filter left out is NULL and matches everything.
SELECT * FROM fixture.widgets
WHERE org_id = @org_id
  AND (sqlc.narg('state')::text IS NULL OR state = sqlc.narg('state')::text)
  AND (sqlc.narg('name_prefix')::text IS NULL OR name LIKE sqlc.narg('name_prefix')::text || '%')
ORDER BY name, id
LIMIT @page_size;

-- name: WidgetsByIDs :many
-- An IN list: the ids go in as one array parameter, never as a list built into the text.
SELECT * FROM fixture.widgets
WHERE org_id = @org_id AND id = ANY(@ids::uuid[])
ORDER BY name, id;

-- name: SortedWidgets :many
-- Sorting by a closed set of columns: the caller picks one of the names below, and anything else sorts by name. The
-- column is never taken from the caller as text.
SELECT * FROM fixture.widgets
WHERE org_id = @org_id
ORDER BY
    CASE WHEN @sort::text = 'created' THEN created_at END,
    CASE WHEN @sort::text = 'state' THEN state END,
    name, id
LIMIT @page_size;

-- name: WidgetsAfter :many
-- Keyset paging: ask for the rows after the last one seen, in a total order (name, then id), and take one page. The
-- first page passes the lowest possible values. It stays fast on the last page, and no row is skipped or repeated when
-- rows are added while the user pages.
SELECT * FROM fixture.widgets
WHERE org_id = @org_id AND (name, id) > (@after_name::text, @after_id::uuid)
ORDER BY name, id
LIMIT @page_size;

-- name: CreateWidgets :many
-- Bulk insert: the columns go in as parallel arrays and are zipped back into rows, in one statement and one round trip.
INSERT INTO fixture.widgets (org_id, id, name)
SELECT @org_id::uuid, unnest(@ids::uuid[]), unnest(@names::text[])
RETURNING *;
