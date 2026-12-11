-- Queries the test helper runs as the throwaway server's administrator.

-- name: LockServer :exec
-- Serialises the tests of every package that share one server while they make the shared template.
SELECT pg_advisory_lock(@key::bigint);

-- name: UnlockServer :exec
SELECT pg_advisory_unlock(@key::bigint);

-- name: DatabaseExists :one
SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_database WHERE datname = @name::text);

-- name: Setting :one
-- The value of a run-time setting of the session, to show that the pool set the limits it promised.
SELECT current_setting(@name::text)::text;

-- name: LoginName :one
SELECT current_user::text;

-- name: ServerTime :one
-- The server's clock in whole seconds, so the helper dates the databases it makes without reading the time itself.
SELECT extract(epoch FROM now())::bigint AS seconds;

-- name: ListTestDatabases :many
-- Every database the helper makes (clones, templates, templates being built) with the note that dates a template.
SELECT d.datname::text AS name, coalesce(shobj_description(d.oid, 'pg_database'), '')::text AS note
FROM pg_catalog.pg_database d
WHERE d.datname LIKE 'lw\_test\_%' OR d.datname LIKE 'lw\_tpl\_%'
ORDER BY 1;
