-- name: ForceState :one
-- Writes the state and the previous state by hand, as a statement that is not the tenancy part's would.
UPDATE kernel.organizations SET state = @state::text, previous_state = sqlc.narg('previous_state')::text WHERE id = @id RETURNING state;

-- name: RewriteSlug :exec
UPDATE kernel.organizations SET slug = @slug WHERE id = @id;

-- name: RewriteHomeCell :exec
UPDATE kernel.organizations SET home_cell = @home_cell WHERE id = @id;

-- name: RewriteID :exec
UPDATE kernel.organizations SET id = @new_id WHERE id = @id;

-- name: RemoveOrganization :exec
DELETE FROM kernel.organizations WHERE id = @id;

-- name: InsertWithSlug :exec
INSERT INTO kernel.organizations (id, slug, name, home_cell) VALUES (@id, @slug, 'Name', 'c1');

-- name: TouchLedger :exec
-- A write the application login has no right to: the ledger belongs to the owner.
UPDATE kernel.schema_migrations SET name = name WHERE version < 0;
