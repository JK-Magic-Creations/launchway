-- The four database logins of the data layer, with throwaway passwords, on a throwaway server. Safe to run again. The erase
-- login inherits nothing, so a membership granted to it by mistake gives it no right until it switches role (and the login
-- check refuses any membership).
DO $roles$
DECLARE login text;
BEGIN
    FOREACH login IN ARRAY ARRAY['lw_owner', 'lw_app', 'lw_read'] LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = login) THEN
            EXECUTE format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS', login, login);
        END IF;
    END LOOP;
    IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'lw_erase') THEN
        CREATE ROLE lw_erase LOGIN PASSWORD 'lw_erase' NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS NOINHERIT;
    END IF;
END
$roles$;
