-- name: LedgerExists :one
-- Whether the ledger has been made yet: it has not before the first migration of the kernel.
SELECT (to_regclass('kernel.schema_migrations') IS NOT NULL)::boolean AS has_ledger;

-- name: ListApplied :many
SELECT source, version, name, checksum
FROM kernel.schema_migrations
ORDER BY source, version;

-- name: InsertApplied :exec
INSERT INTO kernel.schema_migrations (id, source, version, name, checksum, is_transactional, duration_ms)
VALUES (@id, @source, @version, @name, @checksum, @is_transactional, @duration_ms);

-- name: TryLockMigrations :one
-- One runner at a time, across every process that migrates the same database. The runner asks again and again instead
-- of waiting inside one statement: a statement that waits holds a snapshot, and a concurrent index build in the
-- runner that has the lock waits for every older snapshot to end, so the two would wait for each other for ever.
SELECT pg_try_advisory_lock(@key::bigint)::boolean AS locked;

-- name: UnlockMigrations :exec
SELECT pg_advisory_unlock(@key::bigint);

-- name: SessionLogin :one
-- The login the session was opened with, and whether it is a superuser.
SELECT r.rolname::text AS login, coalesce(r.rolsuper, false)::boolean AS is_superuser
FROM pg_catalog.pg_roles r
WHERE r.rolname = session_user;

-- name: IsIndexInvalid :one
-- Whether a failed concurrent build left this index behind: it costs writes and serves no query.
SELECT EXISTS (
    SELECT 1
    FROM pg_catalog.pg_index i
    JOIN pg_catalog.pg_class c ON c.oid = i.indexrelid
    JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
    WHERE NOT i.indisvalid AND n.nspname = @schema_name::text AND c.relname = @index_name::text
)::boolean AS is_invalid;
