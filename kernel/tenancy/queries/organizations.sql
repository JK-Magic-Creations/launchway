-- name: InsertOrganization :one
INSERT INTO kernel.organizations (id, slug, name, home_cell, create_key)
VALUES (@id, @slug, @name, @home_cell, sqlc.narg('create_key'))
RETURNING *;

-- name: GetOrganizationByID :one
SELECT * FROM kernel.organizations WHERE id = @id;

-- name: GetOrganizationBySlug :one
SELECT * FROM kernel.organizations WHERE slug = @slug;

-- name: GetOrganizationByCreateKey :one
SELECT * FROM kernel.organizations WHERE create_key = @create_key;

-- name: ListOrganizations :many
-- Keyset paging in id order (ids are time-ordered), so the last page is as cheap as the first and nothing is counted.
SELECT *
FROM kernel.organizations
WHERE id > @after_id::uuid
  AND home_cell = @home_cell
  AND (sqlc.narg('state')::text IS NULL OR state = sqlc.narg('state')::text)
ORDER BY id
LIMIT @page_size::int;

-- name: RenameOrganization :one
UPDATE kernel.organizations
SET name = @name, updated_at = now()
WHERE id = @id AND home_cell = @home_cell AND state IN ('active', 'suspended')
RETURNING *;

-- name: TransitionOrganization :one
-- One step along the line of states. The old state becomes previous_state in the same statement, so the table's own CHECK
-- refuses any step that is not on the line even if this query were wrong.
UPDATE kernel.organizations
SET previous_state = state, state = @to_state::text, updated_at = now()
WHERE id = @id AND home_cell = @home_cell AND state = ANY(@from_states::text[])
RETURNING *;

-- name: BindOrganization :one
-- Binds the transaction to the Organization (the one statement that does) and says what state it is in and which cell it
-- lives in. No row, no binding: an Organization that does not exist is never bound.
SELECT set_config(@setting::text, o.id::text, true)::text AS bound, o.state, o.home_cell
FROM kernel.organizations o
WHERE o.id = @id;

-- name: LockOrganization :one
-- Takes a shared lock on the row for the rest of the transaction, so a state change waits for the writers that began
-- before it and every writer after it sees the new state. Only a read-write transaction can take it.
SELECT state, home_cell FROM kernel.organizations WHERE id = @id FOR SHARE;
