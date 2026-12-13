-- name: SetOrg :exec
-- Binds the transaction to an Organization the way the tenancy part will: the policy of the table reads this setting.
SELECT set_config('launchway.org', sqlc.arg(org)::text, true);

-- name: MarkRecorded :exec
-- Marks the transaction as one that recorded an entry, the mark the ledger's own trigger sets when an entry's row is written: the
-- test double of the recorder keeps its entries in memory and writes no row, so it marks the transaction itself.
SELECT set_config('launchway.unit_recorded', 'on', true);

-- name: LeakOrg :exec
-- Binds the whole session, not the transaction: what a hostile or mistaken statement could do. Only a test runs it.
SELECT set_config('launchway.org', sqlc.arg(org)::text, false);

-- name: CreateWidget :one
INSERT INTO fixture.widgets (org_id, id, name)
VALUES (@org_id, @id, @name)
RETURNING *;

-- name: GetWidget :one
SELECT * FROM fixture.widgets WHERE org_id = @org_id AND id = @id;

-- name: ListWidgets :many
SELECT * FROM fixture.widgets WHERE org_id = @org_id ORDER BY name;

-- name: RenameWidget :one
UPDATE fixture.widgets SET name = @name WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: CountVisibleWidgets :one
-- Every row the login can see: row-level security, not the query, decides which Organization's.
SELECT count(*) FROM fixture.widgets;

-- name: Sleep :exec
SELECT pg_sleep(sqlc.arg(seconds)::float8);

-- name: MoveWidget :one
-- Moves a row to another Organization: what a hostile or mistaken statement could try. The database refuses it.
UPDATE fixture.widgets SET org_id = @to_org WHERE org_id = @org_id AND id = @id
RETURNING *;

-- name: DeleteWidget :execrows
-- Removes a widget of the Organization and says how many rows went: none when there is no such widget.
DELETE FROM fixture.widgets WHERE org_id = @org_id AND id = @id;
