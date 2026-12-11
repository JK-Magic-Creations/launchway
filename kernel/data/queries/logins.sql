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
    has_database_privilege(r.oid, current_database(), 'CREATE')::boolean AS can_create_in_database
FROM pg_catalog.pg_roles r
WHERE r.rolname = session_user;
