-- The three database logins of the data layer, with throwaway passwords, on a throwaway server. Safe to run again.
DO $roles$
DECLARE login text;
BEGIN
    FOREACH login IN ARRAY ARRAY['lw_owner', 'lw_app', 'lw_read'] LOOP
        IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = login) THEN
            EXECUTE format('CREATE ROLE %I LOGIN PASSWORD %L NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS', login, login);
        END IF;
    END LOOP;
END
$roles$;
