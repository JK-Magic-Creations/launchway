-- name: CreateServer :one
-- A new Git server of the Organization. A name another Git server holds is refused by the unique index.
INSERT INTO git.servers (org_id, id, name, name_key, run_by, state, is_default, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, @run_by, @state, false, now(), now())
RETURNING *;

-- name: CreateDefaultServer :one
-- The default Git server of the Organization, run by the platform and ready; no row when another writer made it first.
INSERT INTO git.servers (org_id, id, name, name_key, run_by, state, is_default, created_at, updated_at)
VALUES (@org_id, @id, @name, @name_key, 'platform', 'ready', true, now(), now())
ON CONFLICT DO NOTHING
RETURNING *;

-- name: DefaultServer :one
-- The default Git server of the Organization.
SELECT * FROM git.servers WHERE org_id = @org_id AND is_default;

-- name: ServerByID :one
-- A Git server of the Organization.
SELECT * FROM git.servers WHERE org_id = @org_id AND id = @id;

-- name: ListServers :many
-- The Git servers of the Organization, in the order of their ids, after a cursor.
SELECT * FROM git.servers WHERE org_id = @org_id AND id > @after::uuid ORDER BY id LIMIT @size;

-- name: EraseServers :execrows
-- A batch of an Organization's Git servers that hold no repository, for its deletion, after its repositories.
DELETE FROM git.servers
WHERE git.servers.org_id = @org_id::uuid AND git.servers.id IN (
    SELECT s.id FROM git.servers s
    WHERE s.org_id = @org_id::uuid
      AND NOT EXISTS (SELECT 1 FROM git.repositories r WHERE r.org_id = s.org_id AND r.git_server_id = s.id)
    ORDER BY s.id LIMIT @batch::int
);
