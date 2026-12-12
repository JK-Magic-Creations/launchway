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
INSERT INTO kernel.organizations (id, slug, home_cell) VALUES (@id, @slug, 'c1');

-- name: InsertWithState :exec
-- Writes a new row with the state and the previous state by hand, as a statement that is not the tenancy part's would.
INSERT INTO kernel.organizations (id, slug, state, previous_state, home_cell)
VALUES (@id, @slug, @state::text, sqlc.narg('previous_state')::text, 'c1');

-- name: TouchLedger :exec
-- A write the application login has no right to: the ledger belongs to the owner.
UPDATE kernel.schema_migrations SET name = name WHERE version < 0;

-- name: SeedOrganizations :exec
-- Makes many Organizations in one statement, with ids that grow with the number (the order UUIDv7 gives), for the plan tests.
INSERT INTO kernel.organizations (id, slug, home_cell)
SELECT ('00000000-0000-7000-8000-' || lpad(to_hex(n), 12, '0'))::uuid, 'org' || n::text, @home_cell::text
FROM generate_series(1, @count::int) AS n;

-- name: SuspendEveryNth :exec
UPDATE kernel.organizations SET state = 'suspended' WHERE home_cell = @home_cell::text AND (('x' || right(id::text, 12))::bit(48)::bigint % @every::int) = 0;

-- name: BeginDeletingAllButEveryNth :exec
-- The first step of the line for most of a cell's Organizations: all but every n-th one.
UPDATE kernel.organizations SET state = 'deleting' WHERE home_cell = @home_cell::text AND (('x' || right(id::text, 12))::bit(48)::bigint % @every::int) <> 0;

-- name: FinishDeletingAll :exec
-- The second step: everything being deleted is deleted (the rows stay for ever, as the table keeps its history).
UPDATE kernel.organizations SET state = 'deleted' WHERE home_cell = @home_cell::text AND state = 'deleting';

-- name: TouchKeys :execrows
-- Writes the keys of one state by hand, as a statement that is not the key store's would, and changes nothing about them.
UPDATE kernel.org_keys SET retired_at = retired_at WHERE org_id = @org_id AND state = @state::text;

-- name: ForceErasers :one
-- Writes the state and the participants of a deletion by hand, as a statement that is not the tenancy part's would.
UPDATE kernel.organizations SET state = @state::text, erasers = @erasers::text[] WHERE id = @id RETURNING state;

-- name: InsertWithErasers :exec
-- Writes a new row with participants of a deletion by hand.
INSERT INTO kernel.organizations (id, slug, home_cell, erasers) VALUES (@id, @slug, 'c1', @erasers::text[]);
