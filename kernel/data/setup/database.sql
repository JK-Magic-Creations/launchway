-- Prepares one database for the three logins of the data layer:
--   lw_owner  creates and changes the schema (it runs the migrations) and owns every table; nothing else uses it
--   lw_app    what the server connects as: reads and writes the rows of tables it does not own, runs no DDL
--   lw_read   reads rows, nothing else (reports, support, backups)
-- Run it once, as the database's administrator, after the logins exist and before the first migration.

-- Nobody else may use the database, and the logins have no right beyond what is granted here.
DO $setup$
BEGIN
    EXECUTE format('REVOKE ALL ON DATABASE %I FROM PUBLIC', current_database());
    EXECUTE format('GRANT CONNECT ON DATABASE %I TO lw_owner, lw_app, lw_read', current_database());
    EXECUTE format('GRANT CREATE ON DATABASE %I TO lw_owner', current_database());
END
$setup$;

-- The default schema is the owner's alone: nobody else creates in it, so nobody can plant a function that hides a
-- built-in one.
REVOKE ALL ON SCHEMA public FROM PUBLIC;
ALTER SCHEMA public OWNER TO lw_owner;
GRANT USAGE ON SCHEMA public TO lw_app, lw_read;

-- What the owner creates from now on is usable by the other two logins, and by nobody else.
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner GRANT USAGE ON SCHEMAS TO lw_app, lw_read;
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO lw_app;
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner GRANT SELECT ON TABLES TO lw_read;
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO lw_app;
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner GRANT SELECT ON SEQUENCES TO lw_read;
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;
ALTER DEFAULT PRIVILEGES FOR ROLE lw_owner GRANT EXECUTE ON FUNCTIONS TO lw_app, lw_read;

-- A second lock behind the missing rights: any DDL statement in a session of the application login is refused. The
-- function and the trigger belong to the administrator, so the application login cannot drop them.
CREATE FUNCTION public.lw_refuse_application_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF session_user = 'lw_app' THEN
        RAISE EXCEPTION 'the application login runs no DDL (%); migrations run as the owner login', tg_tag
            USING ERRCODE = 'insufficient_privilege';
    END IF;
END
$guard$;
CREATE EVENT TRIGGER lw_refuse_application_ddl ON ddl_command_start EXECUTE FUNCTION public.lw_refuse_application_ddl();
