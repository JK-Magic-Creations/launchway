-- Queries the test helper runs as the throwaway server's administrator.

-- name: LockServer :exec
-- Serialises the tests of every package that share one server while they make the shared template.
SELECT pg_advisory_lock(@key::bigint);

-- name: UnlockServer :exec
SELECT pg_advisory_unlock(@key::bigint);

-- name: DatabaseExists :one
SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_database WHERE datname = @name::text);
