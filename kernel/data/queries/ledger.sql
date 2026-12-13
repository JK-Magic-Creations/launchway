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
-- The login the session was opened with and the facts that decide whether it may run migrations. The login itself must not be
-- a superuser, have BYPASSRLS or replicate (logical decoding reads every row whatever the policy says). It must not reach, by
-- any chain of memberships, a role that does any of those or that is a predefined role other than the ones listed: the
-- predefined roles that run programs or read and write files on the server (pg_execute_server_program, pg_read_server_files,
-- pg_write_server_files) read the tables around row security, and a new predefined role is refused until someone lists it. The
-- listed ones (pg_read_all_data, pg_write_all_data, pg_maintain) stay allowed: they are still subject to row security.
-- Every membership counts, direct or through other roles, whether or not the role inherits it: SET ROLE reaches it.
WITH RECURSIVE session AS (
    SELECT r.oid, r.rolname, r.rolsuper, r.rolbypassrls, r.rolreplication FROM pg_catalog.pg_roles r WHERE r.rolname = session_user
), reached(roleid) AS (
    SELECT m.roleid FROM pg_catalog.pg_auth_members m JOIN session s ON m.member = s.oid
    UNION
    SELECT m.roleid FROM pg_catalog.pg_auth_members m JOIN reached ON m.member = reached.roleid
)
SELECT
    s.rolname::text AS login,
    coalesce(s.rolsuper, false)::boolean AS is_superuser,
    coalesce(s.rolbypassrls, false)::boolean AS bypasses_row_security,
    coalesce(s.rolreplication, false)::boolean AS can_replicate,
    EXISTS (
        SELECT 1 FROM reached JOIN pg_catalog.pg_roles g ON g.oid = reached.roleid
        WHERE g.rolsuper OR g.rolbypassrls OR g.rolreplication
           OR (g.rolname LIKE 'pg\_%' AND g.rolname <> ALL (sqlc.arg(allowed_predefined)::text[]))
    )::boolean AS reaches_privileged_role
FROM session s;

-- name: InvalidIndexes :many
-- The invalid indexes of one schema: what a failed concurrent build leaves behind. They cost writes and serve no query.
SELECT c.relname::text AS index_name
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class c ON c.oid = i.indexrelid
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE NOT i.indisvalid AND n.nspname = @schema_name::text
ORDER BY c.relname;

-- name: TableRights :many
-- A table and, below it, every partition of it (the tree is walked through pg_inherits, so a partition made later is in it), with
-- what one login may do to each (the right to insert counted on the table and on its columns) and whether the wall holds it: row-level security enabled and forced, and exactly one policy.
WITH RECURSIVE tree AS (
    SELECT c.oid FROM pg_catalog.pg_class c
    JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
    WHERE n.nspname = @schema_name::text AND c.relname = @table_name::text
    UNION ALL
    SELECT i.inhrelid FROM tree t JOIN pg_catalog.pg_inherits i ON i.inhparent = t.oid
)
SELECT
    c.relname::text AS table_name,
    has_table_privilege(@login::text, c.oid, 'SELECT')::boolean AS can_select,
    has_table_privilege(@login::text, c.oid, 'INSERT')::boolean AS can_insert,
    -- Whether the login may insert rows naming some of the columns (a grant on the table, or on columns), and whether one of the
    -- columns it may name is txn_at, the database's own time of the writing transaction.
    (has_table_privilege(@login::text, c.oid, 'INSERT') OR EXISTS (
        SELECT 1 FROM pg_catalog.pg_attribute a
        CROSS JOIN LATERAL aclexplode(a.attacl) x
        JOIN pg_catalog.pg_roles r ON r.oid = x.grantee
        WHERE a.attrelid = c.oid AND a.attnum > 0 AND NOT a.attisdropped AND x.privilege_type = 'INSERT' AND r.rolname = @login::text
    ))::boolean AS can_insert_rows,
    (has_table_privilege(@login::text, c.oid, 'INSERT') OR EXISTS (
        SELECT 1 FROM pg_catalog.pg_attribute a
        CROSS JOIN LATERAL aclexplode(a.attacl) x
        JOIN pg_catalog.pg_roles r ON r.oid = x.grantee
        WHERE a.attrelid = c.oid AND a.attname = 'txn_at' AND x.privilege_type = 'INSERT' AND r.rolname = @login::text
    ))::boolean AS can_insert_txn_at,
    has_table_privilege(@login::text, c.oid, 'UPDATE')::boolean AS can_update,
    has_table_privilege(@login::text, c.oid, 'DELETE')::boolean AS can_delete,
    has_table_privilege(@login::text, c.oid, 'TRUNCATE')::boolean AS can_truncate,
    (c.relrowsecurity AND c.relforcerowsecurity)::boolean AS is_walled,
    (SELECT count(*) FROM pg_catalog.pg_policy p WHERE p.polrelid = c.oid)::int AS policies
FROM tree t
JOIN pg_catalog.pg_class c ON c.oid = t.oid
ORDER BY c.relname;

-- name: MissingLogins :many
-- The logins named that do not exist on the server, in name order.
SELECT l.name::text AS login
FROM unnest(sqlc.arg(logins)::text[]) AS l(name)
WHERE NOT EXISTS (SELECT 1 FROM pg_catalog.pg_roles r WHERE r.rolname = l.name)
ORDER BY l.name;
