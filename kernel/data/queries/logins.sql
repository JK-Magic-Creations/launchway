-- name: LoginFacts :one
-- What the session's login is and what it owns or may create: the facts the application checks about itself before it
-- serves anything.
SELECT
    coalesce(r.rolsuper, false)::boolean AS is_superuser,
    coalesce(r.rolcreaterole, false)::boolean AS can_create_roles,
    coalesce(r.rolcreatedb, false)::boolean AS can_create_databases,
    coalesce(r.rolbypassrls, false)::boolean AS bypasses_row_security,
    coalesce(r.rolreplication, false)::boolean AS can_replicate,
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_class c
        WHERE c.relowner = r.oid AND c.relkind IN ('r', 'p', 'v', 'm', 'S', 'f')
    )::boolean AS owns_relations,
    EXISTS (SELECT 1 FROM pg_catalog.pg_namespace n WHERE n.nspowner = r.oid)::boolean AS owns_schemas,
    EXISTS (SELECT 1 FROM pg_catalog.pg_proc p WHERE p.proowner = r.oid)::boolean AS owns_functions,
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_namespace n
        WHERE n.nspname NOT LIKE 'pg\_%' AND n.nspname <> 'information_schema'
          AND has_schema_privilege(r.oid, n.oid, 'CREATE')
    )::boolean AS can_create_in_schema,
    has_database_privilege(r.oid, current_database(), 'CREATE')::boolean AS can_create_in_database,
    -- Any membership at all, however it was granted (inherit or not, with or without the right to SET ROLE): a role
    -- the login belongs to can carry rights this query cannot see, such as BYPASSRLS or a predefined pg_ role.
    EXISTS (SELECT 1 FROM pg_catalog.pg_auth_members m WHERE m.member = r.oid)::boolean AS has_memberships,
    -- Owning anything: a table, a type, a function, a schema, the database.
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_shdepend d
        WHERE d.refclassid = 'pg_catalog.pg_authid'::regclass AND d.refobjid = r.oid AND d.deptype = 'o'
          AND d.dbid IN (0, (SELECT db.oid FROM pg_catalog.pg_database db WHERE db.datname = current_database()))
    )::boolean AS owns_objects,
    -- EXECUTE on a function whose rights were set by hand (its ACL is not the default, which gives everyone EXECUTE): a
    -- function the setup revoked from everyone, such as a file reader, that the login was given back.
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_proc p
        WHERE p.proacl IS NOT NULL AND has_function_privilege(r.oid, p.oid, 'EXECUTE')
          AND (p.pronamespace::regnamespace::text || '.' || p.proname) <> ALL (sqlc.arg(listed_functions)::text[])
    )::boolean AS has_unlisted_execute,
    -- A right on a server setting (GRANT ... ON PARAMETER), which lets the login change it for the session.
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_parameter_acl a, LATERAL aclexplode(a.paracl) x WHERE x.grantee = r.oid
    )::boolean AS has_parameter_rights,
    -- Default privileges that name the login, as the role they are set for or as a grantee: objects made later come with
    -- rights nobody reviewed.
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_default_acl d
        WHERE d.defaclrole = r.oid OR EXISTS (SELECT 1 FROM aclexplode(d.defaclacl) x WHERE x.grantee = r.oid)
    )::boolean AS has_default_privileges,
    -- A setting stored for the login, for the database or for everyone, other than the timeouts the setup stores.
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_db_role_setting s, unnest(s.setconfig) c
        WHERE s.setrole IN (0, r.oid)
          AND s.setdatabase IN (0, (SELECT db.oid FROM pg_catalog.pg_database db WHERE db.datname = current_database()))
          AND split_part(c, '=', 1) <> ALL (sqlc.arg(listed_settings)::text[])
    )::boolean AS has_unlisted_settings,
    EXISTS (
        SELECT 1 FROM pg_catalog.pg_class c
        WHERE c.relkind IN ('r', 'p')
          AND (has_table_privilege(r.oid, c.oid, 'TRUNCATE') OR has_table_privilege(r.oid, c.oid, 'TRIGGER')
               OR has_table_privilege(r.oid, c.oid, 'REFERENCES'))
    )::boolean AS has_heavy_table_rights
FROM pg_catalog.pg_roles r
WHERE r.rolname = session_user;

-- name: TransactionLimit :one
-- The session's transaction_timeout, in milliseconds, and where it came from: stored on the login ('user', or 'database user' when
-- stored on the login in this database), or another source (the address, the server's defaults).
SELECT s.setting::bigint AS ms, s.source::text AS source FROM pg_catalog.pg_settings s WHERE s.name = 'transaction_timeout';
