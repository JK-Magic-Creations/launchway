-- Prepares one database for the four logins of the data layer (their names are filled in from configuration):
--   {{.Owner}}  creates and changes the schema (it runs the migrations) and owns every table; nothing else uses it
--   {{.App}}    what the server connects as: reads and writes the rows of tables it does not own, runs no DDL
--   {{.Read}}   reads rows, nothing else (reports, support, backups)
--   {{.Erase}}  deletes the ledger of an Organization that is being deleted, and nothing else (the migration runner grants
--               its rights on the kernel's schema, ledger.sql)
-- Run it once, as the database's administrator, after the logins exist and before the first migration. The rights on
-- tables are not set here: the migration runner grants them after each migration, by one fixed rule (grants.sql).

-- The default schema is the owner's alone: nobody else creates in it, so nobody can plant a function that hides a
-- built-in one.
REVOKE ALL ON SCHEMA public FROM PUBLIC;
ALTER SCHEMA public OWNER TO {{.Owner}};
GRANT USAGE ON SCHEMA public TO {{.App}}, {{.Read}};

-- Nothing the owner creates is callable by everybody.
ALTER DEFAULT PRIVILEGES FOR ROLE {{.Owner}} REVOKE EXECUTE ON FUNCTIONS FROM PUBLIC;

-- A second lock behind the missing rights: any DDL statement in a session of the application, read or erase login is
-- refused. The schema, the function and the trigger belong to the administrator who runs this script, not to the
-- owner login, so the owner cannot drop, replace or disable them either.
CREATE SCHEMA lw_guard;
REVOKE ALL ON SCHEMA lw_guard FROM PUBLIC;
CREATE FUNCTION lw_guard.refuse_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $guard$
BEGIN
    IF session_user IN ('{{.App}}', '{{.Read}}', '{{.Erase}}') THEN
        RAISE EXCEPTION 'the application login runs no DDL (%); migrations run as the owner login', tg_tag
            USING ERRCODE = 'insufficient_privilege';
    END IF;
END
$guard$;
CREATE EVENT TRIGGER lw_refuse_ddl ON ddl_command_start EXECUTE FUNCTION lw_guard.refuse_ddl();
