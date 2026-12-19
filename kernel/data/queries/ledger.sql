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

-- name: OwnsKernelSchema :one
-- Whether the session's login owns the schema of the kernel: the login that migrated it.
SELECT EXISTS (
    SELECT 1 FROM pg_catalog.pg_namespace n JOIN pg_catalog.pg_roles r ON r.oid = n.nspowner
    WHERE n.nspname = 'kernel' AND r.rolname = session_user
)::boolean AS owns;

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

-- name: TableKind :many
-- The kind of a table of a schema, as pg_class.relkind (r a table, p a partitioned table): no row when there is none.
SELECT c.relkind::text AS kind
FROM pg_catalog.pg_class c
JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
WHERE n.nspname = @schema_name::text AND c.relname = @table_name::text;

-- name: IndexDefinition :many
-- What the runner compares of an index of a schema before it skips building it: the table it is on, whether it is the index
-- of a partitioned table, valid, unique, has a predicate or expressions, its method, whether every key is ascending with the
-- default operator class and none is an INCLUDE column, and its key columns in order. No row when there is no such index.
SELECT tn.nspname::text AS table_schema, t.relname::text AS table_name, (ic.relkind = 'I')::boolean AS is_partitioned,
       i.indisvalid AS is_valid, i.indisunique AS is_unique, (i.indpred IS NOT NULL)::boolean AS has_predicate,
       (i.indexprs IS NOT NULL)::boolean AS has_expressions, am.amname::text AS method,
       (i.indnkeyatts = i.indnatts
        AND NOT EXISTS (SELECT 1 FROM unnest(i.indoption::int2[]) AS o (flags) WHERE o.flags <> 0)
        AND NOT EXISTS (SELECT 1 FROM unnest(i.indclass::oid[]) AS k (class_oid)
                        JOIN pg_catalog.pg_opclass oc ON oc.oid = k.class_oid WHERE NOT oc.opcdefault))::boolean AS is_plain,
       ARRAY(SELECT a.attname::text
             FROM unnest(i.indkey::int2[]) WITH ORDINALITY AS k (attnum, place)
             JOIN pg_catalog.pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = k.attnum
             ORDER BY k.place)::text[] AS columns
FROM pg_catalog.pg_index i
JOIN pg_catalog.pg_class ic ON ic.oid = i.indexrelid
JOIN pg_catalog.pg_namespace n ON n.oid = ic.relnamespace
JOIN pg_catalog.pg_class t ON t.oid = i.indrelid
JOIN pg_catalog.pg_namespace tn ON tn.oid = t.relnamespace
JOIN pg_catalog.pg_am am ON am.oid = ic.relam
WHERE n.nspname = @schema_name::text AND ic.relname = @index_name::text;

-- name: PartitionCount :one
-- How many partitions a partitioned table of a schema has, a partition being detached among them.
SELECT count(*)::bigint
FROM pg_catalog.pg_class t
JOIN pg_catalog.pg_namespace tn ON tn.oid = t.relnamespace
JOIN pg_catalog.pg_inherits h ON h.inhparent = t.oid
WHERE tn.nspname = @schema_name::text AND t.relname = @table_name::text;

-- name: PartitionsOf :many
-- The partitions of a partitioned table of a schema, each with the name of its index that is attached to the table's index
-- of the given name ('' for none). A partition being detached (a concurrent detach that stopped half way) is left out: the
-- index of the table is valid without it, and an index cannot be attached to it.
SELECT pn.nspname::text AS schema_name, p.relname::text AS table_name, p.relkind::text AS kind,
       COALESCE((SELECT ci.relname
                 FROM pg_catalog.pg_inherits ih
                 JOIN pg_catalog.pg_index ix ON ix.indexrelid = ih.inhrelid
                 JOIN pg_catalog.pg_class ci ON ci.oid = ih.inhrelid
                 JOIN pg_catalog.pg_class pi ON pi.oid = ih.inhparent
                 WHERE ix.indrelid = p.oid AND pi.relname = @index_name::text AND pi.relnamespace = t.relnamespace), '')::text AS attached_index
FROM pg_catalog.pg_class t
JOIN pg_catalog.pg_namespace tn ON tn.oid = t.relnamespace
JOIN pg_catalog.pg_inherits h ON h.inhparent = t.oid
JOIN pg_catalog.pg_class p ON p.oid = h.inhrelid
JOIN pg_catalog.pg_namespace pn ON pn.oid = p.relnamespace
WHERE tn.nspname = @schema_name::text AND t.relname = @table_name::text AND NOT h.inhdetachpending
ORDER BY p.relname;
