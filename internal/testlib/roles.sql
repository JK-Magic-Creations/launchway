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
-- The application login's limits, as the pool sets them in production.
ALTER ROLE lw_app SET statement_timeout = '30s';
ALTER ROLE lw_app SET idle_in_transaction_session_timeout = '10s';
ALTER ROLE lw_read SET default_transaction_read_only = on;
